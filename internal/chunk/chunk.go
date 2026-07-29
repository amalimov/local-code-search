// Package chunk extracts logical Go declarations from source files using
// Tree-sitter and produces structured Chunk values ready for embedding.
package chunk

// Chunk represents a single indexable declaration extracted from a Go source file.
type Chunk struct {
	// ID is a deterministic UUID derived from repository, path, symbol, and position.
	ID string

	RepositoryID   string
	RepositoryRoot string

	// Path is relative to RepositoryRoot.
	Path string

	Language string // always "go"
	Package  string

	// Symbol is the declared name. Methods include the receiver:
	// e.g. (*InventoryService).Collect
	Symbol string

	// SymbolType is one of: function, method, type, const, var
	SymbolType string

	// StartLine and EndLine are 1-based and inclusive.
	StartLine int
	EndLine   int

	// Content is the raw source text of the declaration.
	Content string

	// EmbeddingText is the formatted text sent to the embedding model.
	EmbeddingText string

	// ContentHash is the hex-encoded SHA-256 of EmbeddingText.
	ContentHash string
}
