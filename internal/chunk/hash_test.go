package chunk

import (
	"strings"
	"testing"
)

func TestPointID_Deterministic(t *testing.T) {
	id1 := PointID("repo", "path/to/file.go", "function", "MyFunc", 10)
	id2 := PointID("repo", "path/to/file.go", "function", "MyFunc", 10)
	if id1 != id2 {
		t.Errorf("PointID not deterministic: %s vs %s", id1, id2)
	}
}

func TestPointID_UniquePerSymbol(t *testing.T) {
	a := PointID("repo", "file.go", "function", "A", 1)
	b := PointID("repo", "file.go", "function", "B", 1)
	if a == b {
		t.Error("different symbols should produce different IDs")
	}
}

func TestPointID_UniquePerLine(t *testing.T) {
	a := PointID("repo", "file.go", "function", "A", 1)
	b := PointID("repo", "file.go", "function", "A", 2)
	if a == b {
		t.Error("different start lines should produce different IDs")
	}
}

func TestPointID_UUIDFormat(t *testing.T) {
	id := PointID("repo", "file.go", "function", "Foo", 5)
	// UUID v5: 8-4-4-4-12 hex chars
	parts := strings.Split(id, "-")
	if len(parts) != 5 {
		t.Fatalf("UUID should have 5 parts, got %d: %s", len(parts), id)
	}
	want := []int{8, 4, 4, 4, 12}
	for i, p := range parts {
		if len(p) != want[i] {
			t.Errorf("part %d: want %d hex chars, got %d (%s)", i, want[i], len(p), p)
		}
	}
}

func TestContentHash_Deterministic(t *testing.T) {
	h1 := ContentHash("hello world")
	h2 := ContentHash("hello world")
	if h1 != h2 {
		t.Error("ContentHash not deterministic")
	}
}

func TestContentHash_DiffersOnChange(t *testing.T) {
	h1 := ContentHash("hello")
	h2 := ContentHash("hello!")
	if h1 == h2 {
		t.Error("different inputs should produce different hashes")
	}
}

func TestContentHash_IsHex(t *testing.T) {
	h := ContentHash("test")
	for _, c := range h {
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			t.Errorf("hash contains non-hex char %q: %s", c, h)
		}
	}
}
