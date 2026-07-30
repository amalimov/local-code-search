// Package search embeds a query string and retrieves ranked results from the
// vector store.
package search

import (
	"context"
	"fmt"

	"github.com/amalimov/local-code-search/internal/embed"
	"github.com/amalimov/local-code-search/internal/files"
	"github.com/amalimov/local-code-search/internal/qdrantstore"
)

// Options controls a single search request.
type Options struct {
	Limit         uint64
	PathPrefix    string
	SymbolType    string
	MinScore      float32
	DocumentTypes []string
}

// Searcher embeds queries and fetches results from the vector store.
type Searcher struct {
	embedder embed.Embedder
	store    qdrantstore.VectorStore
}

// New creates a Searcher.
func New(embedder embed.Embedder, store qdrantstore.VectorStore) *Searcher {
	return &Searcher{embedder: embedder, store: store}
}

// Search resolves the repository identity from repoPath, embeds query,
// and returns ranked results.
func (s *Searcher) Search(ctx context.Context, repoPath, query string, opts Options) ([]qdrantstore.SearchResult, error) {
	if opts.Limit == 0 {
		opts.Limit = 8
	}

	root, err := files.ResolveGitRoot(ctx, repoPath)
	if err != nil {
		return nil, fmt.Errorf("resolve git root: %w", err)
	}
	repoID, err := files.RepositoryID(ctx, root)
	if err != nil {
		return nil, fmt.Errorf("repository id: %w", err)
	}

	vecs, err := s.embedder.Embed(ctx, []string{query})
	if err != nil {
		return nil, fmt.Errorf("embed query: %w", err)
	}
	if len(vecs) == 0 {
		return nil, fmt.Errorf("embedder returned no vectors")
	}

	filter := qdrantstore.SearchFilter{
		RepositoryID:  repoID,
		PathPrefix:    opts.PathPrefix,
		SymbolType:    opts.SymbolType,
		DocumentTypes: opts.DocumentTypes,
		MinScore:      opts.MinScore,
	}

	results, err := s.store.Search(ctx, vecs[0], filter, opts.Limit)
	if err != nil {
		return nil, fmt.Errorf("search: %w", err)
	}
	return results, nil
}
