// Package chunk extracts logical Go declarations from source files using
// Tree-sitter and produces structured Chunk values ready for embedding.
package chunk

// DocumentType constants for the two supported document kinds.
const (
	DocumentTypeSourceSymbol = "source_symbol"
	DocumentTypeFileSummary  = "file_summary"
)

// Chunk represents one indexable document — either a source symbol or a file summary.
type Chunk struct {
	ID             string
	RepositoryID   string
	RepositoryRoot string
	Path           string  // relative to RepositoryRoot
	Language       string  // always "go"
	Package        string

	// DocumentType is DocumentTypeSourceSymbol or DocumentTypeFileSummary.
	// Empty string is treated as DocumentTypeSourceSymbol for backward compatibility.
	DocumentType string

	// Source-symbol fields (zero for file_summary).
	Symbol     string
	SymbolType string
	StartLine  int
	EndLine    int

	Content       string
	EmbeddingText string
	ContentHash   string // hex SHA-256 of EmbeddingText

	// Summary-specific fields (zero for source_symbol).
	SourceHash           string
	SummaryHash          string
	SummaryModel         string
	SummaryPromptVersion string
	IsTestFile           bool
}

// EffectiveDocumentType returns DocumentTypeSourceSymbol for empty DocumentType,
// preserving backward compatibility with pre-summary indexed points.
func (c Chunk) EffectiveDocumentType() string {
	if c.DocumentType == "" {
		return DocumentTypeSourceSymbol
	}
	return c.DocumentType
}
