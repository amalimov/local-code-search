package qdrantstore

import (
	"context"
	"fmt"
	"strings"

	"github.com/amalimov/local-code-search/internal/chunk"
	"github.com/qdrant/go-client/qdrant"
)

const upsertBatchSize = 64

// QdrantStore implements VectorStore against a Qdrant gRPC endpoint.
//
// # Refresh strategy (v1 limitation)
//
// Indexing a repository follows a non-atomic sequence:
//  1. Parse and embed all files (may be slow).
//  2. EnsureCollection.
//  3. DeleteByRepository — brief window where old index is gone.
//  4. Upsert new points.
//
// If the process is interrupted between steps 3 and 4, the index for that
// repository will be empty until the next successful full re-index. Points
// belonging to other repositories are never affected.
type QdrantStore struct {
	client     *qdrant.Client
	collection string
}

// New creates a QdrantStore connected to host:port.
func New(host string, port int, collection string) (*QdrantStore, error) {
	client, err := qdrant.NewClient(&qdrant.Config{
		Host: host,
		Port: port,
	})
	if err != nil {
		return nil, fmt.Errorf("connect to qdrant %s:%d: %w", host, port, err)
	}
	return &QdrantStore{client: client, collection: collection}, nil
}

// Close releases the gRPC connection.
func (s *QdrantStore) Close() error {
	return s.client.Close()
}

// EnsureCollection creates the collection when absent, or verifies compatibility.
func (s *QdrantStore) EnsureCollection(ctx context.Context, vectorSize uint64) error {
	exists, err := s.client.CollectionExists(ctx, s.collection)
	if err != nil {
		return fmt.Errorf("check collection %q: %w", s.collection, err)
	}

	if !exists {
		if err := s.client.CreateCollection(ctx, &qdrant.CreateCollection{
			CollectionName: s.collection,
			VectorsConfig: qdrant.NewVectorsConfig(&qdrant.VectorParams{
				Size:     vectorSize,
				Distance: qdrant.Distance_Cosine,
			}),
		}); err != nil {
			return fmt.Errorf("create collection %q: %w", s.collection, err)
		}
		return nil
	}

	// Verify that the existing collection is compatible.
	info, err := s.client.GetCollectionInfo(ctx, s.collection)
	if err != nil {
		return fmt.Errorf("get collection info %q: %w", s.collection, err)
	}

	cfg := info.GetConfig()
	if cfg == nil || cfg.GetParams() == nil {
		return fmt.Errorf("collection %q has no config", s.collection)
	}
	vc := cfg.GetParams().GetVectorsConfig()
	if vc == nil {
		return fmt.Errorf("collection %q has no vector config", s.collection)
	}
	switch v := vc.Config.(type) {
	case *qdrant.VectorsConfig_Params:
		if v.Params.Size != vectorSize {
			return fmt.Errorf("collection %q has vector size %d, model requires %d",
				s.collection, v.Params.Size, vectorSize)
		}
		if v.Params.Distance != qdrant.Distance_Cosine {
			return fmt.Errorf("collection %q uses distance %v, need Cosine",
				s.collection, v.Params.Distance)
		}
	default:
		return fmt.Errorf("collection %q uses named vectors (not supported)", s.collection)
	}
	return nil
}

// Upsert writes embedded chunks in batches.
func (s *QdrantStore) Upsert(ctx context.Context, chunks []EmbeddedChunk) error {
	for start := 0; start < len(chunks); start += upsertBatchSize {
		end := min(start+upsertBatchSize, len(chunks))
		if err := s.upsertBatch(ctx, chunks[start:end]); err != nil {
			return fmt.Errorf("upsert batch %d–%d: %w", start, end-1, err)
		}
	}
	return nil
}

func (s *QdrantStore) upsertBatch(ctx context.Context, chunks []EmbeddedChunk) error {
	points := make([]*qdrant.PointStruct, len(chunks))
	for i, ec := range chunks {
		points[i] = &qdrant.PointStruct{
			Id:      qdrant.NewID(ec.Chunk.ID),
			Vectors: qdrant.NewVectors(ec.Vector...),
			Payload: chunkPayload(ec),
		}
	}
	_, err := s.client.Upsert(ctx, &qdrant.UpsertPoints{
		CollectionName: s.collection,
		Points:         points,
	})
	return err
}

func chunkPayload(ec EmbeddedChunk) map[string]*qdrant.Value {
	c := ec.Chunk
	return map[string]*qdrant.Value{
		"repository_id":          strVal(c.RepositoryID),
		"repository_root":        strVal(c.RepositoryRoot),
		"path":                   strVal(c.Path),
		"language":               strVal(c.Language),
		"package":                strVal(c.Package),
		"symbol":                 strVal(c.Symbol),
		"symbol_type":            strVal(c.SymbolType),
		"start_line":             intVal(int64(c.StartLine)),
		"end_line":               intVal(int64(c.EndLine)),
		"content":                strVal(c.Content),
		"content_hash":           strVal(c.ContentHash),
		"embedding_model":        strVal(ec.Model),
		"document_type":          strVal(c.EffectiveDocumentType()),
		"source_hash":            strVal(c.SourceHash),
		"summary_model":          strVal(c.SummaryModel),
		"summary_prompt_version": strVal(c.SummaryPromptVersion),
		"is_test_file":           boolVal(c.IsTestFile),
	}
}

// DeleteByRepository removes all points whose payload field repository_id
// equals repositoryID. No other repository's points are modified.
func (s *QdrantStore) DeleteByRepository(ctx context.Context, repositoryID string) error {
	_, err := s.client.Delete(ctx, &qdrant.DeletePoints{
		CollectionName: s.collection,
		Points: &qdrant.PointsSelector{
			PointsSelectorOneOf: &qdrant.PointsSelector_Filter{
				Filter: repoFilter(repositoryID),
			},
		},
	})
	return err
}

// Search queries the collection, applying repository and optional symbol-type
// filters in Qdrant, then filters by path prefix and document type client-side.
func (s *QdrantStore) Search(ctx context.Context, query []float32, f SearchFilter, limit uint64) ([]SearchResult, error) {
	fetchLimit := limit
	needsClientFilter := f.PathPrefix != "" || len(f.DocumentTypes) > 0
	if f.PathPrefix != "" {
		fetchLimit = min(limit*5, 500)
	}
	if len(f.DocumentTypes) > 0 {
		fetchLimit = min(fetchLimit*3, 1500)
	}

	qFilter := repoFilter(f.RepositoryID)
	// Only add symbol_type filter when not exclusively searching file_summary docs.
	onlyFileSummary := len(f.DocumentTypes) == 1 && f.DocumentTypes[0] == "file_summary"
	if f.SymbolType != "" && !onlyFileSummary {
		qFilter.Must = append(qFilter.Must, &qdrant.Condition{
			ConditionOneOf: &qdrant.Condition_Field{
				Field: &qdrant.FieldCondition{
					Key:   "symbol_type",
					Match: &qdrant.Match{MatchValue: &qdrant.Match_Keyword{Keyword: f.SymbolType}},
				},
			},
		})
	}

	hits, err := s.client.Query(ctx, &qdrant.QueryPoints{
		CollectionName: s.collection,
		Query:          qdrant.NewQuery(query...),
		Filter:         qFilter,
		Limit:          qdrant.PtrOf(fetchLimit),
		WithPayload:    qdrant.NewWithPayload(true),
	})
	if err != nil {
		return nil, fmt.Errorf("qdrant query: %w", err)
	}

	docTypeSet := make(map[string]bool, len(f.DocumentTypes))
	for _, dt := range f.DocumentTypes {
		docTypeSet[dt] = true
	}

	var results []SearchResult
	for _, hit := range hits {
		if hit.Score < f.MinScore {
			continue
		}
		c, err := payloadToChunk(hit.Payload)
		if err != nil {
			continue
		}
		if f.PathPrefix != "" && !strings.HasPrefix(c.Path, f.PathPrefix) {
			continue
		}
		if len(docTypeSet) > 0 && !docTypeSet[c.EffectiveDocumentType()] {
			continue
		}
		results = append(results, SearchResult{Score: hit.Score, Chunk: c})
		if uint64(len(results)) >= limit {
			break
		}
	}
	_ = needsClientFilter
	return results, nil
}

func repoFilter(repositoryID string) *qdrant.Filter {
	return &qdrant.Filter{
		Must: []*qdrant.Condition{
			{
				ConditionOneOf: &qdrant.Condition_Field{
					Field: &qdrant.FieldCondition{
						Key: "repository_id",
						Match: &qdrant.Match{
							MatchValue: &qdrant.Match_Keyword{Keyword: repositoryID},
						},
					},
				},
			},
		},
	}
}

func docTypeFilter(repositoryID, docType string) *qdrant.Filter {
	f := repoFilter(repositoryID)
	f.Must = append(f.Must, &qdrant.Condition{
		ConditionOneOf: &qdrant.Condition_Field{
			Field: &qdrant.FieldCondition{
				Key:   "document_type",
				Match: &qdrant.Match{MatchValue: &qdrant.Match_Keyword{Keyword: docType}},
			},
		},
	})
	return f
}

// GetExistingSummaries returns metadata for all file_summary points belonging
// to repositoryID. Used by the indexer to determine which summaries can be
// reused without calling the LLM. Queries up to 10 000 points per call.
func (s *QdrantStore) GetExistingSummaries(ctx context.Context, repositoryID string) ([]ExistingSummaryMeta, error) {
	limit := uint32(10000)
	points, err := s.client.Scroll(ctx, &qdrant.ScrollPoints{
		CollectionName: s.collection,
		Filter:         docTypeFilter(repositoryID, "file_summary"),
		Limit:          &limit,
		WithPayload:    qdrant.NewWithPayload(true),
	})
	if err != nil {
		return nil, fmt.Errorf("scroll existing summaries: %w", err)
	}
	result := make([]ExistingSummaryMeta, 0, len(points))
	for _, p := range points {
		path := strPayload(p.Payload, "path")
		if path == "" {
			continue
		}
		result = append(result, ExistingSummaryMeta{
			Path:                 path,
			SourceHash:           strPayload(p.Payload, "source_hash"),
			SummaryModel:         strPayload(p.Payload, "summary_model"),
			SummaryPromptVersion: strPayload(p.Payload, "summary_prompt_version"),
			EmbeddingText:        strPayload(p.Payload, "content"),
			SummaryHash:          strPayload(p.Payload, "content_hash"),
		})
	}
	return result, nil
}

// CountSummariesByRepository returns the number of file_summary points for repositoryID.
func (s *QdrantStore) CountSummariesByRepository(ctx context.Context, repositoryID string) (uint64, error) {
	n, err := s.client.Count(ctx, &qdrant.CountPoints{
		CollectionName: s.collection,
		Filter:         docTypeFilter(repositoryID, "file_summary"),
		Exact:          qdrant.PtrOf(true),
	})
	if err != nil {
		return 0, err
	}
	return n, nil
}

func payloadToChunk(p map[string]*qdrant.Value) (chunk.Chunk, error) {
	get := func(key string) string {
		if v, ok := p[key]; ok {
			if sv, ok := v.Kind.(*qdrant.Value_StringValue); ok {
				return sv.StringValue
			}
		}
		return ""
	}
	getInt := func(key string) int {
		if v, ok := p[key]; ok {
			if iv, ok := v.Kind.(*qdrant.Value_IntegerValue); ok {
				return int(iv.IntegerValue)
			}
		}
		return 0
	}
	getBool := func(key string) bool {
		if v, ok := p[key]; ok {
			if bv, ok := v.Kind.(*qdrant.Value_BoolValue); ok {
				return bv.BoolValue
			}
		}
		return false
	}

	repoID := get("repository_id")
	if repoID == "" {
		return chunk.Chunk{}, fmt.Errorf("missing repository_id in payload")
	}
	return chunk.Chunk{
		RepositoryID:         repoID,
		RepositoryRoot:       get("repository_root"),
		Path:                 get("path"),
		Language:             get("language"),
		Package:              get("package"),
		Symbol:               get("symbol"),
		SymbolType:           get("symbol_type"),
		StartLine:            getInt("start_line"),
		EndLine:              getInt("end_line"),
		Content:              get("content"),
		ContentHash:          get("content_hash"),
		DocumentType:         get("document_type"),
		SourceHash:           get("source_hash"),
		SummaryModel:         get("summary_model"),
		SummaryPromptVersion: get("summary_prompt_version"),
		IsTestFile:           getBool("is_test_file"),
	}, nil
}

// CountByRepository returns the number of indexed points for repositoryID.
// It is best-effort; returns 0 without error if counting is unavailable.
func (s *QdrantStore) CountByRepository(ctx context.Context, repositoryID string) (uint64, error) {
	resp, err := s.client.Count(ctx, &qdrant.CountPoints{
		CollectionName: s.collection,
		Filter:         repoFilter(repositoryID),
		Exact:          qdrant.PtrOf(true),
	})
	if err != nil {
		return 0, err
	}
	return resp, nil
}

func strVal(s string) *qdrant.Value {
	return &qdrant.Value{Kind: &qdrant.Value_StringValue{StringValue: s}}
}

func intVal(i int64) *qdrant.Value {
	return &qdrant.Value{Kind: &qdrant.Value_IntegerValue{IntegerValue: i}}
}

func boolVal(b bool) *qdrant.Value {
	return &qdrant.Value{Kind: &qdrant.Value_BoolValue{BoolValue: b}}
}

func strPayload(p map[string]*qdrant.Value, key string) string {
	v, ok := p[key]
	if !ok {
		return ""
	}
	sv, ok := v.Kind.(*qdrant.Value_StringValue)
	if !ok {
		return ""
	}
	return sv.StringValue
}
