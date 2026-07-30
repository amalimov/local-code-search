package qdrantstore

import (
	"context"
	"strings"
)

// FakeVectorStore is an in-memory VectorStore for use in tests.
// It is not thread-safe.
type FakeVectorStore struct {
	Points            []EmbeddedChunk
	EnsureErr         error
	UpsertErr         error
	DeleteErr         error
	SearchErr         error
	SummaryQueryErr   error
	ExistingSummaries []ExistingSummaryMeta // pre-seeded for cache tests
	EnsureCalled      bool
	EnsureCalledWith  uint64
	DeletedRepos      []string
}

func (f *FakeVectorStore) EnsureCollection(_ context.Context, vectorSize uint64) error {
	f.EnsureCalled = true
	f.EnsureCalledWith = vectorSize
	return f.EnsureErr
}

func (f *FakeVectorStore) Upsert(_ context.Context, chunks []EmbeddedChunk) error {
	if f.UpsertErr != nil {
		return f.UpsertErr
	}
	f.Points = append(f.Points, chunks...)
	return nil
}

func (f *FakeVectorStore) DeleteByRepository(_ context.Context, repositoryID string) error {
	if f.DeleteErr != nil {
		return f.DeleteErr
	}
	f.DeletedRepos = append(f.DeletedRepos, repositoryID)
	var remaining []EmbeddedChunk
	for _, p := range f.Points {
		if p.Chunk.RepositoryID != repositoryID {
			remaining = append(remaining, p)
		}
	}
	f.Points = remaining
	return nil
}

func (f *FakeVectorStore) Search(_ context.Context, _ []float32, filter SearchFilter, limit uint64) ([]SearchResult, error) {
	if f.SearchErr != nil {
		return nil, f.SearchErr
	}
	docTypeSet := make(map[string]bool)
	for _, dt := range filter.DocumentTypes {
		docTypeSet[dt] = true
	}
	var results []SearchResult
	for _, p := range f.Points {
		if p.Chunk.RepositoryID != filter.RepositoryID {
			continue
		}
		if filter.SymbolType != "" && p.Chunk.SymbolType != filter.SymbolType {
			continue
		}
		if filter.PathPrefix != "" && !strings.HasPrefix(p.Chunk.Path, filter.PathPrefix) {
			continue
		}
		if len(docTypeSet) > 0 && !docTypeSet[p.Chunk.EffectiveDocumentType()] {
			continue
		}
		results = append(results, SearchResult{Score: 1.0, Chunk: p.Chunk})
		if uint64(len(results)) >= limit {
			break
		}
	}
	return results, nil
}

func (f *FakeVectorStore) GetExistingSummaries(_ context.Context, repositoryID string) ([]ExistingSummaryMeta, error) {
	if f.SummaryQueryErr != nil {
		return nil, f.SummaryQueryErr
	}
	// Also scan Points for any file_summary documents already upserted.
	var result []ExistingSummaryMeta
	result = append(result, f.ExistingSummaries...)
	for _, p := range f.Points {
		if p.Chunk.RepositoryID == repositoryID && p.Chunk.DocumentType == "file_summary" {
			result = append(result, ExistingSummaryMeta{
				Path:                 p.Chunk.Path,
				SourceHash:           p.Chunk.SourceHash,
				SummaryModel:         p.Chunk.SummaryModel,
				SummaryPromptVersion: p.Chunk.SummaryPromptVersion,
				EmbeddingText:        p.Chunk.EmbeddingText,
				SummaryHash:          p.Chunk.ContentHash,
			})
		}
	}
	return result, nil
}

func (f *FakeVectorStore) CountSummariesByRepository(_ context.Context, repositoryID string) (uint64, error) {
	var n uint64
	for _, p := range f.Points {
		if p.Chunk.RepositoryID == repositoryID && p.Chunk.DocumentType == "file_summary" {
			n++
		}
	}
	return n, nil
}

func (f *FakeVectorStore) Close() error { return nil }

func (f *FakeVectorStore) CountByRepository(_ context.Context, repositoryID string) (uint64, error) {
	var n uint64
	for _, p := range f.Points {
		if p.Chunk.RepositoryID == repositoryID {
			n++
		}
	}
	return n, nil
}
