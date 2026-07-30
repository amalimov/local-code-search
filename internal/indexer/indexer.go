// Package indexer orchestrates the full index pipeline:
// file discovery → chunking → embedding → Qdrant upsert.
package indexer

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/amalimov/local-code-search/internal/chunk"
	"github.com/amalimov/local-code-search/internal/embed"
	"github.com/amalimov/local-code-search/internal/files"
	"github.com/amalimov/local-code-search/internal/qdrantstore"
)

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
}

// Indexer orchestrates the index pipeline.
type Indexer struct {
	embedder    embed.Embedder
	store       qdrantstore.VectorStore
	embedModel  string
	batchSize   int
	maxFileSize int64
	skipDirs    map[string]struct{}
}

// New creates an Indexer.
func New(embedder embed.Embedder, store qdrantstore.VectorStore, embedModel string, batchSize int, maxFileSize int64, skipDirs map[string]struct{}) *Indexer {
	return &Indexer{
		embedder:    embedder,
		store:       store,
		embedModel:  embedModel,
		batchSize:   batchSize,
		maxFileSize: maxFileSize,
		skipDirs:    skipDirs,
	}
}

// Index indexes the repository rooted at repoRoot.
// It resolves repository identity, discovers files, chunks them,
// embeds the chunks, and then atomically replaces the existing index
// for this repository.
//
// See QdrantStore for the documented refresh-window limitation.
func (idx *Indexer) Index(ctx context.Context, repoRoot string) (*Result, error) {
	start := time.Now()

	// Resolve repository identity.
	repoID, err := files.RepositoryID(ctx, repoRoot)
	if err != nil {
		return nil, fmt.Errorf("repository id: %w", err)
	}

	slog.Info("indexing repository", "id", repoID, "root", repoRoot)

	// Step 1: Discover files.
	paths, err := files.Discover(ctx, repoRoot, files.DiscoverConfig{MaxFileSize: idx.maxFileSize, SkipDirs: idx.skipDirs})
	if err != nil {
		return nil, fmt.Errorf("discover files: %w", err)
	}

	res := &Result{
		RepositoryID:    repoID,
		RepositoryRoot:  repoRoot,
		FilesConsidered: len(paths),
	}

	// Step 2: Parse and chunk every file.
	chunker := chunk.NewChunker(repoID, repoRoot)
	var allChunks []chunk.Chunk

	for _, path := range paths {
		src, err := os.ReadFile(path)
		if err != nil {
			res.Warnings = append(res.Warnings, fmt.Sprintf("read %s: %v", path, err))
			res.FilesSkipped++
			continue
		}

		chunks, err := chunker.Extract(path, src)
		if err != nil {
			res.Warnings = append(res.Warnings, fmt.Sprintf("chunk %s: %v", path, err))
			res.FilesSkipped++
			continue
		}

		if len(chunks) == 0 {
			res.FilesSkipped++
			continue
		}

		allChunks = append(allChunks, chunks...)
		res.FilesIndexed++

		rel, _ := filepath.Rel(repoRoot, path)
		slog.Debug("chunked file", "path", rel, "chunks", len(chunks))
	}

	res.ChunksCreated = len(allChunks)
	if len(allChunks) == 0 {
		slog.Info("no chunks extracted", "root", repoRoot)
		res.Duration = time.Since(start)
		return res, nil
	}

	// Step 3: Probe embedding dimension and embed all chunks.
	dim, err := idx.embedder.Probe(ctx)
	if err != nil {
		return nil, fmt.Errorf("probe embedding model: %w", err)
	}
	res.EmbedDimension = dim

	texts := make([]string, len(allChunks))
	for i, c := range allChunks {
		texts[i] = c.EmbeddingText
	}

	vecs, err := idx.embedder.Embed(ctx, texts)
	if err != nil {
		return nil, fmt.Errorf("embed chunks: %w", err)
	}

	// Step 4: EnsureCollection.
	if err := idx.store.EnsureCollection(ctx, dim); err != nil {
		return nil, fmt.Errorf("ensure collection: %w", err)
	}

	// Step 5: Delete old points, then upsert new ones.
	// (Brief gap — see QdrantStore documentation.)
	if err := idx.store.DeleteByRepository(ctx, repoID); err != nil {
		return nil, fmt.Errorf("delete old points: %w", err)
	}

	embedded := make([]qdrantstore.EmbeddedChunk, len(allChunks))
	for i, c := range allChunks {
		embedded[i] = qdrantstore.EmbeddedChunk{
			Chunk:  c,
			Vector: vecs[i],
			Model:  idx.embedModel,
		}
	}

	if err := idx.store.Upsert(ctx, embedded); err != nil {
		return nil, fmt.Errorf("upsert: %w", err)
	}

	res.PointsWritten = len(embedded)
	res.Duration = time.Since(start)

	slog.Info("index complete",
		"repository", repoID,
		"files_indexed", res.FilesIndexed,
		"chunks", res.ChunksCreated,
		"points", res.PointsWritten,
		"duration", res.Duration,
	)
	return res, nil
}
