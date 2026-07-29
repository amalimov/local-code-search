package search

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/amalimov/local-code-search/internal/chunk"
	"github.com/amalimov/local-code-search/internal/qdrantstore"
)

type fakeEmbedder struct{}

func (f *fakeEmbedder) Embed(_ context.Context, inputs []string) ([][]float32, error) {
	vecs := make([][]float32, len(inputs))
	for i := range vecs {
		vecs[i] = []float32{0.1, 0.2, 0.3}
	}
	return vecs, nil
}

func (f *fakeEmbedder) Probe(_ context.Context) (uint64, error) { return 3, nil }

// makeGitRepo creates a temp directory with a .git sub-directory so
// ResolveGitRoot can find the root without needing a real Git installation.
// Tests that use this must be run with git available; for pure unit
// behaviour we skip git-dependent tests if git is absent.
func makeGitRepo(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestSearcher_FiltersByPathPrefix(t *testing.T) {
	store := &qdrantstore.FakeVectorStore{
		Points: []qdrantstore.EmbeddedChunk{
			{Chunk: chunk.Chunk{RepositoryID: "r", Path: "internal/foo.go", SymbolType: "function", Symbol: "Foo"}, Vector: []float32{0.1}},
			{Chunk: chunk.Chunk{RepositoryID: "r", Path: "cmd/main.go", SymbolType: "function", Symbol: "Main"}, Vector: []float32{0.1}},
		},
	}

	s := New(&fakeEmbedder{}, store)
	results, err := s.searchByRepoID(context.Background(), "r", "query", Options{
		Limit:      10,
		PathPrefix: "internal/",
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range results {
		if r.Chunk.Path != "internal/foo.go" {
			t.Errorf("unexpected result path: %s", r.Chunk.Path)
		}
	}
	if len(results) != 1 {
		t.Errorf("want 1 result after path prefix filter, got %d", len(results))
	}
}

func TestSearcher_FiltersBySymbolType(t *testing.T) {
	store := &qdrantstore.FakeVectorStore{
		Points: []qdrantstore.EmbeddedChunk{
			{Chunk: chunk.Chunk{RepositoryID: "r", Path: "f.go", SymbolType: "function", Symbol: "Foo"}, Vector: []float32{0.1}},
			{Chunk: chunk.Chunk{RepositoryID: "r", Path: "f.go", SymbolType: "type", Symbol: "MyType"}, Vector: []float32{0.1}},
		},
	}

	s := New(&fakeEmbedder{}, store)
	results, err := s.searchByRepoID(context.Background(), "r", "query", Options{
		Limit:      10,
		SymbolType: "type",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 || results[0].Chunk.Symbol != "MyType" {
		t.Errorf("unexpected results: %v", results)
	}
}

// searchByRepoID is a test helper that bypasses git root resolution.
func (s *Searcher) searchByRepoID(ctx context.Context, repoID, query string, opts Options) ([]qdrantstore.SearchResult, error) {
	if opts.Limit == 0 {
		opts.Limit = 8
	}
	vecs, err := s.embedder.Embed(ctx, []string{query})
	if err != nil {
		return nil, err
	}
	filter := qdrantstore.SearchFilter{
		RepositoryID: repoID,
		PathPrefix:   opts.PathPrefix,
		SymbolType:   opts.SymbolType,
		MinScore:     opts.MinScore,
	}
	return s.store.Search(ctx, vecs[0], filter, opts.Limit)
}
