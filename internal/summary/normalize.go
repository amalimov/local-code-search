// internal/summary/normalize.go
package summary

import (
	"errors"
	"fmt"
	"strings"
)

// truncate returns s shortened so that its byte length does not exceed maxBytes,
// always cutting on a rune boundary so the result is valid UTF-8.
func truncate(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	b := 0
	for i := range s {
		if i > maxBytes {
			break
		}
		b = i
	}
	return s[:b]
}

const (
	maxPurposeLen = 1000
	maxItemLen    = 1000
	maxKeySymbols = 100
	maxListItems  = 50
)

var genericPhrases = []string{
	"handles data", "contains business logic", "processes requests",
	"manages errors", "performs operations",
}

func NormalizeSummary(s FileSummary) (FileSummary, error) {
	s.Purpose = strings.TrimSpace(s.Purpose)
	if s.Purpose == "" {
		return FileSummary{}, errors.New("summary purpose is empty")
	}
	if isGenericPhrase(s.Purpose) {
		return FileSummary{}, fmt.Errorf("summary purpose is too generic: %q", s.Purpose)
	}
	s.Purpose = truncate(s.Purpose, maxPurposeLen)
	s.Responsibilities = normalizeList(s.Responsibilities, maxListItems)
	s.DataFlow = normalizeList(s.DataFlow, maxListItems)
	s.SideEffects = normalizeList(s.SideEffects, maxListItems)
	s.Dependencies = normalizeList(s.Dependencies, maxListItems)
	s.SearchTerms = normalizeList(s.SearchTerms, maxListItems)
	s.Uncertainties = normalizeList(s.Uncertainties, maxListItems)
	s.KeySymbols = normalizeKeySymbols(s.KeySymbols, maxKeySymbols)
	return s, nil
}

func normalizeList(items []string, max int) []string {
	seen := make(map[string]bool)
	var out []string
	for _, item := range items {
		item = strings.TrimSpace(item)
		if item == "" || seen[item] {
			continue
		}
		item = truncate(item, maxItemLen)
		seen[item] = true
		out = append(out, item)
		if len(out) >= max {
			break
		}
	}
	return out
}

func normalizeKeySymbols(syms []FileSummarySymbol, max int) []FileSummarySymbol {
	seen := make(map[string]bool)
	var out []FileSummarySymbol
	for _, sym := range syms {
		sym.Name = strings.TrimSpace(sym.Name)
		sym.Kind = strings.TrimSpace(sym.Kind)
		sym.Role = strings.TrimSpace(sym.Role)
		if sym.Name == "" {
			continue
		}
		key := sym.Kind + ":" + sym.Name
		if seen[key] {
			continue
		}
		sym.Role = truncate(sym.Role, maxItemLen)
		seen[key] = true
		out = append(out, sym)
		if len(out) >= max {
			break
		}
	}
	return out
}

func isGenericPhrase(s string) bool {
	lower := strings.ToLower(strings.TrimSpace(s))
	for _, p := range genericPhrases {
		if lower == p {
			return true
		}
	}
	return false
}
