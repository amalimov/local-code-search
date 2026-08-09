// Package indexer orchestrates the full index pipeline:
// file discovery → chunking → embedding → Qdrant upsert.
package indexer

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sync/semaphore"

	"github.com/amalimov/local-code-search/internal/chunk"
	"github.com/amalimov/local-code-search/internal/embed"
	"github.com/amalimov/local-code-search/internal/files"
	"github.com/amalimov/local-code-search/internal/qdrantstore"
	"github.com/amalimov/local-code-search/internal/summary"
)

// SummaryOptions controls optional LLM-based file summarization.
// Zero value disables summaries.
type SummaryOptions struct {
	Enabled       bool
	Summarizer    summary.FileSummarizer
	Model         string
	PromptVersion string
	Concurrency   int
	MaxFileSize   int64
}

// Result summarises an indexing run.
type Result struct {
	RepositoryID    string
	RepositoryRoot  string
	FilesConsidered int
	FilesIndexed    int
	FilesSkipped    int
	ChunksCreated   int
	PointsWritten   int
	EmbedDimension  uint64
	Duration        time.Duration
	Warnings        []string

	// Summary statistics (zero when summaries are disabled).
	FilesEligibleForSummary int
	SummariesReused         int
	SummariesGenerated      int
	SummariesSkipped        int
	SummaryFailures         int
	SummaryPointsWritten    int
	SummaryModel            string
	SummaryPromptVersion    string
	SummaryDuration         time.Duration
}

// Indexer orchestrates the index pipeline.
type Indexer struct {
	embedder    embed.Embedder
	store       qdrantstore.VectorStore
	embedModel  string
	batchSize   int
	maxFileSize int64
	skipDirs    map[string]struct{}
	summaryOpts SummaryOptions
	onProgress  ProgressFunc
	progressMu  sync.Mutex
}

// New creates an Indexer.
func New(embedder embed.Embedder, store qdrantstore.VectorStore, embedModel string, batchSize int, maxFileSize int64, skipDirs map[string]struct{}, summaryOpts SummaryOptions) *Indexer {
	return &Indexer{
		embedder:    embedder,
		store:       store,
		embedModel:  embedModel,
		batchSize:   batchSize,
		maxFileSize: maxFileSize,
		skipDirs:    skipDirs,
		summaryOpts: summaryOpts,
	}
}

// WithProgress sets a progress callback invoked at key pipeline points.
// The callback is always called serially. Returns idx for chaining.
func (idx *Indexer) WithProgress(fn ProgressFunc) *Indexer {
	idx.onProgress = fn
	return idx
}

func (idx *Indexer) emitProgress(e ProgressEvent) {
	if idx.onProgress == nil {
		return
	}
	idx.progressMu.Lock()
	defer idx.progressMu.Unlock()
	idx.onProgress(e)
}

// eligibleFile holds data for a file that qualifies for summary generation.
type eligibleFile struct {
	absPath string
	relPath string
	pkg     string
	src     []byte
	symbols []summary.SymbolMetadata
	srcHash string
}

func isEligibleForSummary(relPath string, src []byte, opts SummaryOptions) bool {
	if !opts.Enabled || opts.Summarizer == nil {
		return false
	}
	if int64(len(src)) > opts.MaxFileSize {
		return false
	}
	// Empty or whitespace-only files have no content to summarize.
	if len(strings.TrimSpace(string(src))) == 0 {
		return false
	}
	return true
}

// Index indexes the repository rooted at repoRoot.
// It resolves repository identity, discovers files, chunks them,
// embeds the chunks, and then atomically replaces the existing index
// for this repository.
//
// See QdrantStore for the documented refresh-window limitation.
func (idx *Indexer) Index(ctx context.Context, repoRoot string) (*Result, error) {
	start := time.Now()

	repoID, err := files.RepositoryID(ctx, repoRoot)
	if err != nil {
		return nil, fmt.Errorf("repository id: %w", err)
	}
	slog.Info("indexing repository", "id", repoID, "root", repoRoot)

	paths, err := files.Discover(ctx, repoRoot, files.DiscoverConfig{
		MaxFileSize: idx.maxFileSize,
		SkipDirs:    idx.skipDirs,
	})
	if err != nil {
		return nil, fmt.Errorf("discover files: %w", err)
	}

	res := &Result{
		RepositoryID:    repoID,
		RepositoryRoot:  repoRoot,
		FilesConsidered: len(paths),
	}
	if idx.summaryOpts.Enabled {
		res.SummaryModel = idx.summaryOpts.Model
		res.SummaryPromptVersion = idx.summaryOpts.PromptVersion
	}

	chunker := chunk.NewChunker(repoID, repoRoot)
	var allChunks []chunk.Chunk
	var eligible []eligibleFile

	chunkTotal := len(paths)
	for _, path := range paths {
		chunkStart := time.Now()
		rel, _ := filepath.Rel(repoRoot, path)

		src, err := os.ReadFile(path)
		if err != nil {
			res.Warnings = append(res.Warnings, fmt.Sprintf("read %s: %v", path, err))
			res.FilesSkipped++
			idx.emitProgress(ProgressEvent{
				Stage: "chunking", Path: rel, Done: true, Failed: true,
				Completed: res.FilesIndexed, Total: chunkTotal,
				FileDuration: time.Since(chunkStart), TotalElapsed: time.Since(start),
			})
			continue
		}

		chunks, err := chunker.Extract(path, src)
		if err != nil {
			res.Warnings = append(res.Warnings, fmt.Sprintf("chunk %s: %v", path, err))
			res.FilesSkipped++
			idx.emitProgress(ProgressEvent{
				Stage: "chunking", Path: rel, Done: true, Failed: true,
				Completed: res.FilesIndexed, Total: chunkTotal,
				FileDuration: time.Since(chunkStart), TotalElapsed: time.Since(start),
			})
			continue
		}

		if len(chunks) == 0 {
			res.FilesSkipped++
			idx.emitProgress(ProgressEvent{
				Stage: "chunking", Path: rel, Done: true, Failed: true,
				Completed: res.FilesIndexed, Total: chunkTotal,
				FileDuration: time.Since(chunkStart), TotalElapsed: time.Since(start),
			})
			continue
		}

		allChunks = append(allChunks, chunks...)
		res.FilesIndexed++
		slog.Debug("chunked file", "path", rel, "chunks", len(chunks))
		idx.emitProgress(ProgressEvent{
			Stage: "chunking", Path: rel, Done: true,
			Completed: res.FilesIndexed, Total: chunkTotal,
			FileDuration: time.Since(chunkStart), TotalElapsed: time.Since(start),
		})

		if isEligibleForSummary(rel, src, idx.summaryOpts) {
			syms := chunkSymbols(chunks)
			pkg := ""
			if len(chunks) > 0 {
				pkg = chunks[0].Package
			}
			eligible = append(eligible, eligibleFile{
				absPath: path,
				relPath: rel,
				pkg:     pkg,
				src:     src,
				symbols: syms,
				srcHash: summary.SourceFileHash(src),
			})
		}
	}

	res.FilesEligibleForSummary = len(eligible)
	res.ChunksCreated = len(allChunks)

	if len(allChunks) == 0 {
		slog.Info("no chunks extracted", "root", repoRoot)
		res.Duration = time.Since(start)
		return res, nil
	}

	// Step: query existing summaries before deletion (for cache reuse).
	var existingCache map[string]qdrantstore.ExistingSummaryMeta
	if len(eligible) > 0 {
		existingCache = idx.queryExistingCache(ctx, repoID)
	}

	// Step: generate/reuse summaries.
	var summaryDocs []summary.SummaryDocument
	if len(eligible) > 0 && idx.summaryOpts.Enabled && idx.summaryOpts.Summarizer != nil {
		summaryStart := time.Now()
		summaryDocs, res = idx.runSummaries(ctx, repoID, repoRoot, eligible, existingCache, res, start)
		res.SummaryDuration = time.Since(summaryStart)
	}

	// Step: probe embedding dimension.
	dim, err := idx.embedder.Probe(ctx)
	if err != nil {
		return nil, fmt.Errorf("probe embedding model: %w", err)
	}
	res.EmbedDimension = dim

	// Step: embed source chunks.
	texts := make([]string, len(allChunks))
	for i, c := range allChunks {
		texts[i] = c.EmbeddingText
	}
	vecs, err := idx.embedder.Embed(ctx, texts)
	if err != nil {
		return nil, fmt.Errorf("embed chunks: %w", err)
	}

	// Step: embed summary documents.
	summaryTexts := make([]string, len(summaryDocs))
	for i, d := range summaryDocs {
		summaryTexts[i] = d.EmbeddingText
	}
	var summaryVecs [][]float32
	if len(summaryTexts) > 0 {
		summaryVecs, err = idx.embedder.Embed(ctx, summaryTexts)
		if err != nil {
			return nil, fmt.Errorf("embed summaries: %w", err)
		}
	}

	// Step: ensure collection, delete old points, upsert all.
	if err := idx.store.EnsureCollection(ctx, dim); err != nil {
		return nil, fmt.Errorf("ensure collection: %w", err)
	}
	if err := idx.store.DeleteByRepository(ctx, repoID); err != nil {
		return nil, fmt.Errorf("delete old points: %w", err)
	}

	embedded := make([]qdrantstore.EmbeddedChunk, len(allChunks))
	for i, c := range allChunks {
		embedded[i] = qdrantstore.EmbeddedChunk{Chunk: c, Vector: vecs[i], Model: idx.embedModel}
	}
	for i, d := range summaryDocs {
		c := summaryDocToChunk(d)
		embedded = append(embedded, qdrantstore.EmbeddedChunk{Chunk: c, Vector: summaryVecs[i], Model: idx.embedModel})
	}

	if err := idx.store.Upsert(ctx, embedded); err != nil {
		return nil, fmt.Errorf("upsert: %w", err)
	}

	res.PointsWritten = len(allChunks)
	res.SummaryPointsWritten = len(summaryDocs)
	res.Duration = time.Since(start)

	slog.Info("index complete",
		"repository", repoID,
		"files_indexed", res.FilesIndexed,
		"source_points", res.PointsWritten,
		"summary_points", res.SummaryPointsWritten,
		"duration", res.Duration,
	)
	return res, nil
}

// chunkSymbols extracts SymbolMetadata for the summary prompt.
func chunkSymbols(chunks []chunk.Chunk) []summary.SymbolMetadata {
	syms := make([]summary.SymbolMetadata, 0, len(chunks))
	for _, c := range chunks {
		syms = append(syms, summary.SymbolMetadata{
			Name:      c.Symbol,
			Kind:      c.SymbolType,
			StartLine: c.StartLine,
		})
	}
	return syms
}

// summaryDocToChunk converts a SummaryDocument into a chunk.Chunk for storage.
func summaryDocToChunk(doc summary.SummaryDocument) chunk.Chunk {
	return chunk.Chunk{
		ID:                   doc.ID,
		RepositoryID:         doc.RepositoryID,
		RepositoryRoot:       doc.RepositoryRoot,
		Path:                 doc.Path,
		Language:             "go",
		Package:              doc.Package,
		DocumentType:         chunk.DocumentTypeFileSummary,
		Content:              doc.EmbeddingText,
		EmbeddingText:        doc.EmbeddingText,
		ContentHash:          doc.SummaryHash,
		SourceHash:           doc.SourceHash,
		SummaryModel:         doc.SummaryModel,
		SummaryPromptVersion: doc.SummaryPromptVersion,
		IsTestFile:           doc.IsTestFile,
	}
}

// queryExistingCache queries Qdrant for existing file_summary points and returns
// them indexed by path. Returns empty map on error (cache miss degrades gracefully).
func (idx *Indexer) queryExistingCache(ctx context.Context, repoID string) map[string]qdrantstore.ExistingSummaryMeta {
	sq, ok := idx.store.(qdrantstore.SummaryQuerier)
	if !ok {
		return nil
	}
	metas, err := sq.GetExistingSummaries(ctx, repoID)
	if err != nil {
		slog.Warn("could not query existing summaries (cache disabled)", "err", err)
		return nil
	}
	cache := make(map[string]qdrantstore.ExistingSummaryMeta, len(metas))
	for _, m := range metas {
		cache[m.Path] = m
	}
	return cache
}

type summaryStats struct {
	reused    int
	generated int
	skipped   int
	failures  int
}

func (idx *Indexer) runSummaries(
	ctx context.Context,
	repoID, repoRoot string,
	eligible []eligibleFile,
	cache map[string]qdrantstore.ExistingSummaryMeta,
	res *Result,
	start time.Time,
) ([]summary.SummaryDocument, *Result) {
	concurrency := idx.summaryOpts.Concurrency
	if concurrency < 1 {
		concurrency = 1
	}

	type outcome struct {
		doc    *summary.SummaryDocument
		reused bool
		err    error
	}
	outcomes := make([]outcome, len(eligible))
	sem := semaphore.NewWeighted(int64(concurrency))
	var wg sync.WaitGroup
	var doneCount atomic.Int32
	summaryTotal := len(eligible)

	for i, f := range eligible {
		if ctx.Err() != nil {
			break
		}
		if err := sem.Acquire(ctx, 1); err != nil {
			break
		}
		wg.Add(1)
		go func(i int, f eligibleFile) {
			defer sem.Release(1)
			defer wg.Done()

			fileStart := time.Now()
			idx.emitProgress(ProgressEvent{
				Stage:        "summarizing",
				Path:         f.relPath,
				Completed:    int(doneCount.Load()),
				Total:        summaryTotal,
				TotalElapsed: time.Since(start),
			})

			emitDone := func(reused, failed bool) {
				n := int(doneCount.Add(1))
				idx.emitProgress(ProgressEvent{
					Stage:        "summarizing",
					Path:         f.relPath,
					Done:         true,
					Reused:       reused,
					Failed:       failed,
					Completed:    n,
					Total:        summaryTotal,
					FileDuration: time.Since(fileStart),
					TotalElapsed: time.Since(start),
				})
			}

			// Cache check.
			if cached, ok := cache[f.relPath]; ok {
				if cached.SourceHash == f.srcHash &&
					cached.SummaryModel == idx.summaryOpts.Model &&
					cached.SummaryPromptVersion == idx.summaryOpts.PromptVersion {
					doc := &summary.SummaryDocument{
						ID:                   summary.SummaryPointID(repoID, f.relPath),
						RepositoryID:         repoID,
						RepositoryRoot:       repoRoot,
						Path:                 f.relPath,
						Package:              f.pkg,
						IsTestFile:           strings.HasSuffix(f.relPath, "_test.go"),
						SourceHash:           f.srcHash,
						SummaryHash:          cached.SummaryHash,
						SummaryModel:         idx.summaryOpts.Model,
						SummaryPromptVersion: idx.summaryOpts.PromptVersion,
						EmbeddingText:        cached.EmbeddingText,
					}
					outcomes[i] = outcome{doc: doc, reused: true}
					emitDone(true, false)
					return
				}
			}

			// Generate.
			input := summary.FileSummaryInput{
				RepositoryID: repoID,
				Path:         f.relPath,
				Package:      f.pkg,
				Source:       string(f.src),
				Symbols:      f.symbols,
			}
			fs, err := idx.summaryOpts.Summarizer.SummarizeFile(ctx, input)
			if err != nil {
				slog.Warn("summary generation failed", "path", f.relPath, "err", err)
				outcomes[i] = outcome{err: err}
				emitDone(false, true)
				return
			}

			partialDoc := summary.SummaryDocument{
				RepositoryID:      repoID,
				Path:              f.relPath,
				Package:           f.pkg,
				StructuredSummary: fs,
			}
			embText := summary.SummaryEmbeddingText(partialDoc)
			summaryHash := chunk.ContentHash(embText)

			doc := &summary.SummaryDocument{
				ID:                   summary.SummaryPointID(repoID, f.relPath),
				RepositoryID:         repoID,
				RepositoryRoot:       repoRoot,
				Path:                 f.relPath,
				Package:              f.pkg,
				IsTestFile:           strings.HasSuffix(f.relPath, "_test.go"),
				StructuredSummary:    fs,
				SourceHash:           f.srcHash,
				SummaryHash:          summaryHash,
				SummaryModel:         idx.summaryOpts.Model,
				SummaryPromptVersion: idx.summaryOpts.PromptVersion,
				EmbeddingText:        embText,
			}
			outcomes[i] = outcome{doc: doc}
			emitDone(false, false)
		}(i, f)
	}
	wg.Wait()

	var docs []summary.SummaryDocument
	var allFailed bool
	failCount := 0

	for _, o := range outcomes {
		switch {
		case o.err != nil:
			failCount++
			res.Warnings = append(res.Warnings, fmt.Sprintf("summary failed: %v", o.err))
		case o.doc != nil && o.reused:
			res.SummariesReused++
			docs = append(docs, *o.doc)
		case o.doc != nil:
			res.SummariesGenerated++
			docs = append(docs, *o.doc)
		default:
			res.SummariesSkipped++
		}
	}
	res.SummaryFailures = failCount

	if failCount > 0 && failCount == len(eligible) {
		allFailed = true
		_ = allFailed
		slog.Warn("all summary generations failed — check Ollama availability",
			"model", idx.summaryOpts.Model,
			"failures", failCount,
		)
	}

	return docs, res
}
