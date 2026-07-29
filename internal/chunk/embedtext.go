package chunk

import (
	"fmt"
	"strings"
)

// EmbeddingText constructs the deterministic text sent to the embedding model.
// It never invokes an LLM; the output depends only on the chunk fields.
func EmbeddingText(repositoryID, relPath, pkg, symbolType, symbol, comments, content string) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "Language: Go\n")
	fmt.Fprintf(&sb, "Repository: %s\n", repositoryID)
	fmt.Fprintf(&sb, "File: %s\n", relPath)
	fmt.Fprintf(&sb, "Package: %s\n", pkg)
	fmt.Fprintf(&sb, "Symbol type: %s\n", symbolType)
	fmt.Fprintf(&sb, "Symbol: %s\n", symbol)

	if comments != "" {
		sb.WriteString("\nComments:\n")
		sb.WriteString(comments)
		sb.WriteByte('\n')
	}

	sb.WriteString("\nSource:\n")
	sb.WriteString(content)
	return sb.String()
}
