package indexer

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/amalimov/local-code-search/internal/qdrantstore"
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
	idx := New(embedder, store, "testmodel", 8, 2*1024*1024, nil)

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
