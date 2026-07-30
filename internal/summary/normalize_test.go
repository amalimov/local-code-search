// internal/summary/normalize_test.go
package summary

import (
	"fmt"
	"strings"
	"testing"
)

func TestNormalizeSummary_Valid(t *testing.T) {
	in := FileSummary{
		Purpose:          "  Implements JWT validation for HTTP middleware.  ",
		Responsibilities: []string{" validates tokens ", "parses claims"},
	}
	got, err := NormalizeSummary(in)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.Purpose != "Implements JWT validation for HTTP middleware." {
		t.Errorf("purpose not trimmed: %q", got.Purpose)
	}
	if got.Responsibilities[0] != "validates tokens" {
		t.Errorf("item not trimmed: %q", got.Responsibilities[0])
	}
}

func TestNormalizeSummary_EmptyPurpose(t *testing.T) {
	_, err := NormalizeSummary(FileSummary{Purpose: "   "})
	if err == nil {
		t.Error("expected error for empty purpose")
	}
}

func TestNormalizeSummary_GenericPurpose(t *testing.T) {
	_, err := NormalizeSummary(FileSummary{Purpose: "handles data"})
	if err == nil {
		t.Error("expected error for generic purpose")
	}
}

func TestNormalizeSummary_Deduplication(t *testing.T) {
	in := FileSummary{
		Purpose:     "Implements rate limiting.",
		SearchTerms: []string{"rate limit", "rate limit", "throttle"},
	}
	got, err := NormalizeSummary(in)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.SearchTerms) != 2 {
		t.Errorf("dedup failed: got %v", got.SearchTerms)
	}
}

func TestNormalizeSummary_EmptyItemsRemoved(t *testing.T) {
	in := FileSummary{
		Purpose:          "Parses protobuf messages.",
		Responsibilities: []string{"", "  ", "parses proto"},
	}
	got, err := NormalizeSummary(in)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Responsibilities) != 1 {
		t.Errorf("empty removal failed: got %v", got.Responsibilities)
	}
}

func TestNormalizeSummary_PurposeLengthLimit(t *testing.T) {
	in := FileSummary{Purpose: strings.Repeat("x", maxPurposeLen+100)}
	got, err := NormalizeSummary(in)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Purpose) > maxPurposeLen {
		t.Errorf("purpose not truncated: len=%d", len(got.Purpose))
	}
}

func TestNormalizeSummary_ListSizeLimit(t *testing.T) {
	items := make([]string, maxListItems+10)
	for i := range items {
		items[i] = fmt.Sprintf("item-%d", i)
	}
	in := FileSummary{Purpose: "Manages database connections.", SearchTerms: items}
	got, err := NormalizeSummary(in)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.SearchTerms) > maxListItems {
		t.Errorf("list not capped at %d, got %d", maxListItems, len(got.SearchTerms))
	}
}

func TestNormalizeSummary_UncertaintiesPreserved(t *testing.T) {
	in := FileSummary{
		Purpose:       "Coordinates job scheduling.",
		Uncertainties: []string{"depends on external config not in this file"},
	}
	got, err := NormalizeSummary(in)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Uncertainties) != 1 {
		t.Errorf("uncertainties not preserved: %v", got.Uncertainties)
	}
}

func TestNormalizeSummary_KeySymbolDedup(t *testing.T) {
	in := FileSummary{
		Purpose: "Manages HTTP routing.",
		KeySymbols: []FileSummarySymbol{
			{Name: "Router", Kind: "type", Role: "first"},
			{Name: "Router", Kind: "type", Role: "second"},
		},
	}
	got, err := NormalizeSummary(in)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.KeySymbols) != 1 {
		t.Errorf("key symbol dedup failed: got %d", len(got.KeySymbols))
	}
}
