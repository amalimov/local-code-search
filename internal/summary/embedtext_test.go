// internal/summary/embedtext_test.go
package summary

import (
	"strings"
	"testing"
)

func testDoc() SummaryDocument {
	return SummaryDocument{
		RepositoryID: "myrepo",
		Path:         "internal/store/db.go",
		Package:      "store",
		StructuredSummary: FileSummary{
			Purpose:          "Manages database connection pooling.",
			Responsibilities: []string{"opens connections", "tracks pool size"},
			KeySymbols:       []FileSummarySymbol{{Name: "Pool", Kind: "type", Role: "connection pool manager"}},
			SearchTerms:      []string{"connection pool", "database"},
		},
	}
}

func TestSummaryEmbeddingText_FieldOrder(t *testing.T) {
	text := SummaryEmbeddingText(testDoc())
	sections := []string{
		"Document type: File summary",
		"Language: Go",
		"Repository: myrepo",
		"File: internal/store/db.go",
		"Package: store",
		"Purpose:",
		"Responsibilities:",
		"Key symbols:",
		"Search terms:",
	}
	pos := 0
	for _, sec := range sections {
		idx := strings.Index(text[pos:], sec)
		if idx < 0 {
			t.Errorf("section %q missing or out of order (checked from pos %d)", sec, pos)
			continue
		}
		pos += idx + len(sec)
	}
}

func TestSummaryEmbeddingText_NoTimestamp(t *testing.T) {
	text := strings.ToLower(SummaryEmbeddingText(testDoc()))
	for _, bad := range []string{"timestamp", "created at", "2025", "2026"} {
		if strings.Contains(text, bad) {
			t.Errorf("embedding text must not contain %q", bad)
		}
	}
}

func TestSummaryEmbeddingText_EmptySectionsOmitted(t *testing.T) {
	doc := SummaryDocument{
		RepositoryID:      "r",
		Path:              "f.go",
		Package:           "p",
		StructuredSummary: FileSummary{Purpose: "Parses gRPC messages."},
	}
	text := SummaryEmbeddingText(doc)
	for _, heading := range []string{"Responsibilities:", "Side effects:", "Uncertainties:"} {
		if strings.Contains(text, heading) {
			t.Errorf("empty section %q should be omitted", heading)
		}
	}
}

func TestSummaryEmbeddingText_Deterministic(t *testing.T) {
	doc := testDoc()
	if SummaryEmbeddingText(doc) != SummaryEmbeddingText(doc) {
		t.Error("SummaryEmbeddingText must be deterministic")
	}
}

func TestSummaryEmbeddingText_KeySymbolFormat(t *testing.T) {
	text := SummaryEmbeddingText(testDoc())
	if !strings.Contains(text, "type Pool: connection pool manager") {
		t.Errorf("key symbol format wrong in: %q", text)
	}
}
