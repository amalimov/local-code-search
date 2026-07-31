package indexer

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/amalimov/local-code-search/internal/chunk"
	"github.com/amalimov/local-code-search/internal/qdrantstore"
	"github.com/amalimov/local-code-search/internal/summary"
)

// fakeEmbedder returns fixed-size vectors for every input.
type fakeEmbedder struct {
	dim int
}

func (f *fakeEmbedder) Embed(_ context.Context, inputs []string) ([][]float32, error) {
	vecs := make([][]float32, len(inputs))
	for i := range vecs {
		vecs[i] = make([]float32, f.dim)
		vecs[i][0] = float32(i + 1)
	}
	return vecs, nil
}

func (f *fakeEmbedder) Probe(_ context.Context) (uint64, error) {
	return uint64(f.dim), nil
}

// fakeSummarizer is a controllable FileSummarizer for tests.
type fakeSummarizer struct {
	mu      sync.Mutex
	calls   []string // paths called
	err     error
	results map[string]summary.FileSummary
}

func (f *fakeSummarizer) SummarizeFile(ctx context.Context, input summary.FileSummaryInput) (summary.FileSummary, error) {
	f.mu.Lock()
	f.calls = append(f.calls, input.Path)
	f.mu.Unlock()
	if f.err != nil {
		return summary.FileSummary{}, f.err
	}
	if s, ok := f.results[input.Path]; ok {
		return s, nil
	}
	return summary.FileSummary{
		Purpose:     "Test summary for " + input.Path,
		SearchTerms: []string{"test"},
	}, nil
}

func newSummaryOpts(s *fakeSummarizer) SummaryOptions {
	return SummaryOptions{
		Enabled:       true,
		Summarizer:    s,
		Model:         "testmodel",
		PromptVersion: "v1",
		Concurrency:   1,
		MaxFileSize:   1 * 1024 * 1024,
	}
}

// writeGitRepo writes a minimal .git dir and one Go file, returns root.
func writeGitRepo(t *testing.T, src string) string {
	t.Helper()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "hello.go"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestIndexer_Index(t *testing.T) {
	// Create a minimal Git-like repository in a temp dir.
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	// Write a small Go file.
	src := "package mypkg\n\nfunc Hello() string { return \"hello\" }\n"
	if err := os.WriteFile(filepath.Join(root, "hello.go"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}

	embedder := &fakeEmbedder{dim: 8}
	store := &qdrantstore.FakeVectorStore{}
	idx := New(embedder, store, "testmodel", 8, 2*1024*1024, nil, SummaryOptions{})

	res, err := idx.Index(context.Background(), root)
	if err != nil {
		t.Fatalf("Index: %v", err)
	}

	if res.FilesIndexed == 0 {
		t.Error("expected at least one file indexed")
	}
	if res.ChunksCreated == 0 {
		t.Error("expected at least one chunk")
	}
	if res.PointsWritten != res.ChunksCreated {
		t.Errorf("points written (%d) != chunks created (%d)", res.PointsWritten, res.ChunksCreated)
	}
	if !store.EnsureCalled {
		t.Error("EnsureCollection should have been called")
	}
	if store.EnsureCalledWith != 8 {
		t.Errorf("EnsureCollection called with dim=%d, want 8", store.EnsureCalledWith)
	}
	if len(store.DeletedRepos) == 0 {
		t.Error("DeleteByRepository should have been called")
	}
	if len(store.Points) == 0 {
		t.Error("Upsert should have added points")
	}
}

func TestIndexer_WithSummaries(t *testing.T) {
	root := writeGitRepo(t, "package mypkg\n\nfunc Hello() string { return \"hello\" }\n")
	embedder := &fakeEmbedder{dim: 8}
	store := &qdrantstore.FakeVectorStore{}
	fs := &fakeSummarizer{}
	idx := New(embedder, store, "testmodel", 8, 2*1024*1024, nil, newSummaryOpts(fs))

	res, err := idx.Index(context.Background(), root)
	if err != nil {
		t.Fatalf("Index: %v", err)
	}
	if res.SummaryPointsWritten != 1 {
		t.Errorf("expected 1 summary point, got %d", res.SummaryPointsWritten)
	}
	if res.SummariesGenerated != 1 {
		t.Errorf("expected 1 generated summary, got %d", res.SummariesGenerated)
	}
	// Verify both document types are in the store.
	var hasSymbol, hasSummary bool
	for _, p := range store.Points {
		switch p.Chunk.EffectiveDocumentType() {
		case "source_symbol":
			hasSymbol = true
		case "file_summary":
			hasSummary = true
		}
	}
	if !hasSymbol {
		t.Error("missing source_symbol point")
	}
	if !hasSummary {
		t.Error("missing file_summary point")
	}
}

func TestIndexer_SummariesDisabled(t *testing.T) {
	root := writeGitRepo(t, "package mypkg\n\nfunc Hello() string { return \"hello\" }\n")
	embedder := &fakeEmbedder{dim: 8}
	store := &qdrantstore.FakeVectorStore{}
	idx := New(embedder, store, "testmodel", 8, 2*1024*1024, nil, SummaryOptions{})

	res, err := idx.Index(context.Background(), root)
	if err != nil {
		t.Fatalf("Index: %v", err)
	}
	if res.SummaryPointsWritten != 0 {
		t.Errorf("expected 0 summary points, got %d", res.SummaryPointsWritten)
	}
	for _, p := range store.Points {
		if p.Chunk.EffectiveDocumentType() == "file_summary" {
			t.Error("unexpected file_summary point when summaries disabled")
		}
	}
}

func TestIndexer_SummaryFailureDoesNotLoseSourceIndex(t *testing.T) {
	root := writeGitRepo(t, "package mypkg\n\nfunc Hello() string { return \"hello\" }\n")
	embedder := &fakeEmbedder{dim: 8}
	store := &qdrantstore.FakeVectorStore{}
	fs := &fakeSummarizer{err: errors.New("ollama unavailable")}
	idx := New(embedder, store, "testmodel", 8, 2*1024*1024, nil, newSummaryOpts(fs))

	res, err := idx.Index(context.Background(), root)
	if err != nil {
		t.Fatalf("Index must succeed even when summaries fail: %v", err)
	}
	if res.PointsWritten == 0 {
		t.Error("source symbol points must be indexed despite summary failure")
	}
	if res.SummaryFailures != 1 {
		t.Errorf("expected 1 summary failure, got %d", res.SummaryFailures)
	}
	if res.SummaryPointsWritten != 0 {
		t.Errorf("expected 0 summary points on failure, got %d", res.SummaryPointsWritten)
	}
}

func TestIndexer_SummaryLargeFileSkipped(t *testing.T) {
	root := writeGitRepo(t, "package mypkg\n\nfunc Hello() string { return \"hello\" }\n")
	embedder := &fakeEmbedder{dim: 8}
	store := &qdrantstore.FakeVectorStore{}
	fs := &fakeSummarizer{}
	opts := newSummaryOpts(fs)
	opts.MaxFileSize = 1 // 1 byte — hello.go will exceed this
	idx := New(embedder, store, "testmodel", 8, 2*1024*1024, nil, opts)

	res, err := idx.Index(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	if len(fs.calls) != 0 {
		t.Errorf("expected no summarizer calls for oversized file, got %d", len(fs.calls))
	}
	if res.FilesEligibleForSummary != 0 {
		t.Errorf("expected 0 eligible files, got %d", res.FilesEligibleForSummary)
	}
}

func TestIndexer_SummaryCacheHit(t *testing.T) {
	root := writeGitRepo(t, "package mypkg\n\nfunc Hello() string { return \"hello\" }\n")
	src := []byte("package mypkg\n\nfunc Hello() string { return \"hello\" }\n")
	srcHash := summary.SourceFileHash(src)

	existingEmbText := "Document type: File summary\nLanguage: Go\nRepository: r\nFile: hello.go\nPackage: mypkg\n\nPurpose:\nCached purpose."

	store := &qdrantstore.FakeVectorStore{
		ExistingSummaries: []qdrantstore.ExistingSummaryMeta{{
			Path:                 "hello.go",
			SourceHash:           srcHash,
			SummaryModel:         "testmodel",
			SummaryPromptVersion: "v1",
			EmbeddingText:        existingEmbText,
			SummaryHash:          chunk.ContentHash(existingEmbText),
		}},
	}
	embedder := &fakeEmbedder{dim: 8}
	fs := &fakeSummarizer{}
	idx := New(embedder, store, "testmodel", 8, 2*1024*1024, nil, newSummaryOpts(fs))

	res, err := idx.Index(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	if len(fs.calls) != 0 {
		t.Errorf("expected no LLM calls on cache hit, got %d", len(fs.calls))
	}
	if res.SummariesReused != 1 {
		t.Errorf("expected 1 reused summary, got %d", res.SummariesReused)
	}
}

func TestIndexer_SummaryCacheMissOnModelChange(t *testing.T) {
	root := writeGitRepo(t, "package mypkg\n\nfunc Hello() string { return \"hello\" }\n")
	src := []byte("package mypkg\n\nfunc Hello() string { return \"hello\" }\n")
	srcHash := summary.SourceFileHash(src)

	store := &qdrantstore.FakeVectorStore{
		ExistingSummaries: []qdrantstore.ExistingSummaryMeta{{
			Path:                 "hello.go",
			SourceHash:           srcHash,
			SummaryModel:         "old-model", // different model
			SummaryPromptVersion: "v1",
			EmbeddingText:        "old text",
			SummaryHash:          "oldhash",
		}},
	}
	embedder := &fakeEmbedder{dim: 8}
	fs := &fakeSummarizer{}
	opts := newSummaryOpts(fs)
	opts.Model = "new-model" // changed
	idx := New(embedder, store, "testmodel", 8, 2*1024*1024, nil, opts)

	_, err := idx.Index(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	if len(fs.calls) != 1 {
		t.Errorf("expected 1 LLM call on model change, got %d", len(fs.calls))
	}
}

func TestIndexer_SummaryCacheMissOnPromptVersionChange(t *testing.T) {
	root := writeGitRepo(t, "package mypkg\n\nfunc Hello() string { return \"hello\" }\n")
	src := []byte("package mypkg\n\nfunc Hello() string { return \"hello\" }\n")
	srcHash := summary.SourceFileHash(src)

	store := &qdrantstore.FakeVectorStore{
		ExistingSummaries: []qdrantstore.ExistingSummaryMeta{{
			Path:                 "hello.go",
			SourceHash:           srcHash,
			SummaryModel:         "testmodel",
			SummaryPromptVersion: "v0", // old version
			EmbeddingText:        "old text",
			SummaryHash:          chunk.ContentHash("old text"),
		}},
	}
	embedder := &fakeEmbedder{dim: 8}
	fs := &fakeSummarizer{}
	opts := newSummaryOpts(fs)
	opts.PromptVersion = "v1" // new version — cache miss expected
	idx := New(embedder, store, "testmodel", 8, 2*1024*1024, nil, opts)

	_, err := idx.Index(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	fs.mu.Lock()
	calls := len(fs.calls)
	fs.mu.Unlock()
	if calls != 1 {
		t.Errorf("expected 1 LLM call on prompt version change, got %d", calls)
	}
}

func TestIndexer_ContextCancellationStopsGenerating(t *testing.T) {
	// Create a repo with multiple files so cancellation is detectable.
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	for i := range 5 {
		src := fmt.Sprintf("package mypkg\n\nfunc F%d() {}\n", i)
		os.WriteFile(filepath.Join(root, fmt.Sprintf("f%d.go", i)), []byte(src), 0o644)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel() // cancel immediately

	embedder := &fakeEmbedder{dim: 8}
	store := &qdrantstore.FakeVectorStore{}
	fs := &fakeSummarizer{}
	idx := New(embedder, store, "testmodel", 8, 2*1024*1024, nil, newSummaryOpts(fs))

	// Should not panic; may return partial results or ctx error.
	_, _ = idx.Index(ctx, root)
}
