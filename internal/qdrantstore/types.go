// Package qdrantstore provides the VectorStore interface and a Qdrant
// gRPC implementation.
package qdrantstore

import (
	"context"

	"github.com/amalimov/local-code-search/internal/chunk"
)

// EmbeddedChunk pairs a Chunk with its vector and the model that produced it.
type EmbeddedChunk struct {
	Chunk  chunk.Chunk
	Vector []float32
	Model  string
}

// SearchFilter narrows a vector search query.
type SearchFilter struct {
	RepositoryID string // required
	PathPrefix   string // optional; client-side prefix match
	SymbolType   string // optional; exact match
	MinScore     float32
}

// SearchResult is one ranked hit from a vector search.
type SearchResult struct {
	Score float32
	Chunk chunk.Chunk
}

// VectorStore is the storage abstraction used by the indexer and searcher.
// Implementations must be safe for concurrent use.
type VectorStore interface {
	// EnsureCollection creates the collection when absent, or verifies that an
	// existing collection has compatible dimensions and cosine distance.
	EnsureCollection(ctx context.Context, vectorSize uint64) error

	// Upsert writes embedded chunks into the collection.
	Upsert(ctx context.Context, chunks []EmbeddedChunk) error

	// DeleteByRepository removes all points belonging to repositoryID.
	// Points from other repositories are never touched.
	DeleteByRepository(ctx context.Context, repositoryID string) error

	// Search returns ranked results filtered by f, up to limit entries.
	Search(ctx context.Context, query []float32, f SearchFilter, limit uint64) ([]SearchResult, error)

	// Close releases the underlying gRPC connection.
	Close() error
}
