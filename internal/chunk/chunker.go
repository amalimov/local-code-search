package chunk

import (
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"
	golang "github.com/tree-sitter/tree-sitter-go/bindings/go"
)

// largeChunkWarnBytes triggers a warning when a single chunk's source exceeds
// this size. The chunk is still indexed as-is in v1.
const largeChunkWarnBytes = 64 * 1024

var goLanguage = sitter.NewLanguage(golang.Language())

// Chunker extracts declarations from Go source files using Tree-sitter.
// A single Chunker may be used from multiple goroutines — each call to
// Extract creates its own parser.
type Chunker struct {
	repositoryID   string
	repositoryRoot string
}

// NewChunker creates a Chunker bound to the given repository.
func NewChunker(repositoryID, repositoryRoot string) *Chunker {
	return &Chunker{repositoryID: repositoryID, repositoryRoot: repositoryRoot}
}

// Extract parses the Go source at absPath and returns one Chunk per
// top-level declaration. Files containing no supported declarations
// produce an empty slice without error.
func (c *Chunker) Extract(absPath string, src []byte) ([]Chunk, error) {
	relPath, err := filepath.Rel(c.repositoryRoot, absPath)
	if err != nil {
		return nil, fmt.Errorf("rel path for %s: %w", absPath, err)
	}

	parser := sitter.NewParser()
	defer parser.Close()
	if err := parser.SetLanguage(goLanguage); err != nil {
		return nil, fmt.Errorf("set language: %w", err)
	}

	tree := parser.Parse(src, nil)
	defer tree.Close()

	root := tree.RootNode()
	pkg := extractPackage(root, src)

	var chunks []Chunk
	for i := range root.NamedChildCount() {
		node := root.NamedChild(i)
		kind := node.Kind()

		var symbolType string
		switch kind {
		case "function_declaration":
			symbolType = "function"
		case "method_declaration":
			symbolType = "method"
		case "type_declaration":
			symbolType = "type"
		case "const_declaration":
			symbolType = "const"
		case "var_declaration":
			symbolType = "var"
		default:
			continue
		}

		content := node.Utf8Text(src)
		if len(content) > largeChunkWarnBytes {
			slog.Warn("large chunk — indexed as-is",
				"path", relPath,
				"symbol_type", symbolType,
				"size_bytes", len(content),
			)
		}

		symbol := extractSymbol(node, src, symbolType)
		comments := leadingComments(node, src)
		startLine := int(node.StartPosition().Row) + 1 // 0-based → 1-based
		endLine := int(node.EndPosition().Row) + 1

		embText := EmbeddingText(c.repositoryID, relPath, pkg, symbolType, symbol, comments, content)
		hash := ContentHash(embText)
		id := PointID(c.repositoryID, relPath, symbolType, symbol, startLine)

		chunks = append(chunks, Chunk{
			ID:             id,
			RepositoryID:   c.repositoryID,
			RepositoryRoot: c.repositoryRoot,
			Path:           relPath,
			Language:       "go",
			Package:        pkg,
			Symbol:         symbol,
			SymbolType:     symbolType,
			StartLine:      startLine,
			EndLine:        endLine,
			Content:        content,
			EmbeddingText:  embText,
			ContentHash:    hash,
		})
	}
	return chunks, nil
}

// extractPackage returns the package name declared in the file, or empty string.
func extractPackage(root *sitter.Node, src []byte) string {
	for i := range root.NamedChildCount() {
		child := root.NamedChild(i)
		if child.Kind() == "package_clause" {
			for j := range child.NamedChildCount() {
				n := child.NamedChild(j)
				if n.Kind() == "package_identifier" {
					return n.Utf8Text(src)
				}
			}
		}
	}
	return ""
}

// extractSymbol returns a display name for the declaration.
func extractSymbol(node *sitter.Node, src []byte, symbolType string) string {
	switch symbolType {
	case "function":
		if n := node.ChildByFieldName("name"); n != nil {
			return n.Utf8Text(src)
		}
	case "method":
		recv := receiverTypeName(node, src)
		if n := node.ChildByFieldName("name"); n != nil {
			name := n.Utf8Text(src)
			if recv != "" {
				return recv + "." + name
			}
			return name
		}
	case "type":
		// type_declaration → type_spec → name
		for i := range node.NamedChildCount() {
			spec := node.NamedChild(i)
			if spec.Kind() == "type_spec" {
				if n := spec.ChildByFieldName("name"); n != nil {
					return n.Utf8Text(src)
				}
			}
		}
	case "const", "var":
		// Take the first declared name from the first spec.
		for i := range node.NamedChildCount() {
			spec := node.NamedChild(i)
			switch spec.Kind() {
			case "const_spec", "var_spec":
				if n := spec.ChildByFieldName("name"); n != nil {
					return n.Utf8Text(src)
				}
				// name may be inside a name list (identifier_list)
				for j := range spec.NamedChildCount() {
					child := spec.NamedChild(j)
					if child.Kind() == "identifier" {
						return child.Utf8Text(src)
					}
				}
			}
		}
	}
	// Fallback: return the first token text of the node.
	return strings.SplitN(node.Utf8Text(src), " ", 2)[0]
}

// receiverTypeName returns the formatted receiver type, e.g. "(*Service)" or "(Service)".
func receiverTypeName(methodNode *sitter.Node, src []byte) string {
	recv := methodNode.ChildByFieldName("receiver")
	if recv == nil {
		return ""
	}
	// receiver is a parameter_list; look for the first parameter_declaration.
	for i := range recv.NamedChildCount() {
		param := recv.NamedChild(i)
		if param.Kind() != "parameter_declaration" {
			continue
		}
		typeNode := param.ChildByFieldName("type")
		if typeNode == nil {
			continue
		}
		switch typeNode.Kind() {
		case "pointer_type":
			// *T — find the type_identifier inside
			for j := range typeNode.NamedChildCount() {
				inner := typeNode.NamedChild(j)
				if inner.Kind() == "type_identifier" {
					return "(*" + inner.Utf8Text(src) + ")"
				}
			}
		case "type_identifier":
			return "(" + typeNode.Utf8Text(src) + ")"
		}
	}
	return ""
}

// leadingComments collects consecutive comment siblings immediately preceding node.
func leadingComments(node *sitter.Node, src []byte) string {
	var comments []string
	prev := node.PrevSibling()
	for prev != nil && prev.Kind() == "comment" {
		comments = append([]string{prev.Utf8Text(src)}, comments...)
		prev = prev.PrevSibling()
	}
	return strings.Join(comments, "\n")
}
