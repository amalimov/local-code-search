// internal/summary/types.go
package summary

import "context"

type SymbolMetadata struct {
	Name      string
	Kind      string // function|method|type|const|var
	StartLine int
}

type FileSummaryInput struct {
	RepositoryID string
	Path         string
	Package      string
	Source       string
	Symbols      []SymbolMetadata
}

type FileSummary struct {
	Purpose          string              `json:"purpose"`
	Responsibilities []string            `json:"responsibilities"`
	KeySymbols       []FileSummarySymbol `json:"key_symbols"`
	DataFlow         []string            `json:"data_flow"`
	SideEffects      []string            `json:"side_effects"`
	Dependencies     []string            `json:"dependencies"`
	SearchTerms      []string            `json:"search_terms"`
	Uncertainties    []string            `json:"uncertainties"`
}

type FileSummarySymbol struct {
	Name string `json:"name"`
	Kind string `json:"kind"`
	Role string `json:"role"`
}

type SummaryDocument struct {
	ID                   string
	RepositoryID         string
	RepositoryRoot       string
	Path                 string
	Package              string
	IsTestFile           bool
	StructuredSummary    FileSummary
	SourceHash           string
	SummaryHash          string
	SummaryModel         string
	SummaryPromptVersion string
	EmbeddingText        string
}

type FileSummarizer interface {
	SummarizeFile(ctx context.Context, input FileSummaryInput) (FileSummary, error)
}
