// internal/summary/embedtext.go
package summary

import (
	"fmt"
	"strings"
)

// SummaryEmbeddingText builds the deterministic text sent to the embedding model.
// Field order is fixed. No timestamps are included.
func SummaryEmbeddingText(doc SummaryDocument) string {
	var sb strings.Builder
	s := doc.StructuredSummary

	fmt.Fprintf(&sb, "Document type: File summary\n")
	fmt.Fprintf(&sb, "Language: Go\n")
	fmt.Fprintf(&sb, "Repository: %s\n", doc.RepositoryID)
	fmt.Fprintf(&sb, "File: %s\n", doc.Path)
	fmt.Fprintf(&sb, "Package: %s\n", doc.Package)
	fmt.Fprintf(&sb, "\nPurpose:\n%s\n", s.Purpose)
	writeSection(&sb, "Responsibilities", s.Responsibilities)
	writeKeySymbols(&sb, s.KeySymbols)
	writeSection(&sb, "Data flow", s.DataFlow)
	writeSection(&sb, "Side effects", s.SideEffects)
	writeSection(&sb, "Dependencies", s.Dependencies)
	writeSection(&sb, "Search terms", s.SearchTerms)
	writeSection(&sb, "Uncertainties", s.Uncertainties)

	return strings.TrimRight(sb.String(), "\n")
}

func writeSection(sb *strings.Builder, heading string, items []string) {
	if len(items) == 0 {
		return
	}
	fmt.Fprintf(sb, "\n%s:\n", heading)
	for _, item := range items {
		fmt.Fprintf(sb, "- %s\n", item)
	}
}

func writeKeySymbols(sb *strings.Builder, syms []FileSummarySymbol) {
	if len(syms) == 0 {
		return
	}
	sb.WriteString("\nKey symbols:\n")
	for _, sym := range syms {
		fmt.Fprintf(sb, "- %s %s: %s\n", sym.Kind, sym.Name, sym.Role)
	}
}
