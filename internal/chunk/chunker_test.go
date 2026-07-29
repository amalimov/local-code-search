package chunk

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// fixtureDir returns the path to the testdata/fixtures directory.
func fixtureDir(t *testing.T) string {
	t.Helper()
	_, file, _, _ := runtime.Caller(0)
	// file is .../internal/chunk/chunker_test.go
	// testdata is two levels up at .../testdata/fixtures
	root := filepath.Join(filepath.Dir(file), "..", "..", "testdata", "fixtures")
	abs, err := filepath.Abs(root)
	if err != nil {
		t.Fatal(err)
	}
	return abs
}

func loadFixture(t *testing.T, name string) []byte {
	t.Helper()
	path := filepath.Join(fixtureDir(t), name)
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	return src
}

const (
	fakeRepoID   = "repo-id"
	fakeRepoRoot = "/fake/repo"
)

func TestExtract_Sample(t *testing.T) {
	src := loadFixture(t, "sample.go")
	path := filepath.Join(fakeRepoRoot, "testdata/fixtures/sample.go")

	c := NewChunker(fakeRepoID, fakeRepoRoot)
	chunks, err := c.Extract(path, src)
	if err != nil {
		t.Fatalf("Extract: %v", err)
	}

	bySymbol := make(map[string]Chunk)
	for _, ch := range chunks {
		bySymbol[ch.Symbol] = ch
	}

	// Verify extracted symbol types.
	wantSymbols := []struct {
		symbol     string
		symbolType string
	}{
		{"DefaultTimeout", "const"},
		{"globalState", "var"},
		{"Config", "type"},
		{"Runner", "type"},
		{"NewConfig", "function"},
		{"Service", "type"},
	}

	for _, w := range wantSymbols {
		ch, ok := bySymbol[w.symbol]
		if !ok {
			t.Errorf("missing symbol %q in chunks (got: %v)", w.symbol, symbolList(chunks))
			continue
		}
		if ch.SymbolType != w.symbolType {
			t.Errorf("symbol %q: type=%q, want %q", w.symbol, ch.SymbolType, w.symbolType)
		}
	}
}

func TestExtract_Methods(t *testing.T) {
	src := loadFixture(t, "sample.go")
	path := filepath.Join(fakeRepoRoot, "testdata/fixtures/sample.go")

	c := NewChunker(fakeRepoID, fakeRepoRoot)
	chunks, err := c.Extract(path, src)
	if err != nil {
		t.Fatal(err)
	}

	bySymbol := make(map[string]Chunk)
	for _, ch := range chunks {
		bySymbol[ch.Symbol] = ch
	}

	// Methods should carry receiver type.
	for _, sym := range []string{"(*Service).Run", "(*Service).Stop"} {
		ch, ok := bySymbol[sym]
		if !ok {
			t.Errorf("missing method %q; got: %v", sym, symbolList(chunks))
			continue
		}
		if ch.SymbolType != "method" {
			t.Errorf("%s: want symbol_type=method, got %q", sym, ch.SymbolType)
		}
	}
}

func TestExtract_OneBasedLines(t *testing.T) {
	src := []byte("package p\n\nfunc Foo() {}\n")
	c := NewChunker(fakeRepoID, fakeRepoRoot)
	chunks, err := c.Extract(filepath.Join(fakeRepoRoot, "x.go"), src)
	if err != nil {
		t.Fatal(err)
	}
	if len(chunks) != 1 {
		t.Fatalf("want 1 chunk, got %d", len(chunks))
	}
	if chunks[0].StartLine < 1 {
		t.Errorf("StartLine should be 1-based, got %d", chunks[0].StartLine)
	}
}

func TestExtract_DeterministicID(t *testing.T) {
	src := []byte("package p\n\nfunc Bar() {}\n")
	c := NewChunker(fakeRepoID, fakeRepoRoot)

	chunks1, _ := c.Extract(filepath.Join(fakeRepoRoot, "f.go"), src)
	chunks2, _ := c.Extract(filepath.Join(fakeRepoRoot, "f.go"), src)

	if len(chunks1) == 0 || len(chunks2) == 0 {
		t.Fatal("no chunks extracted")
	}
	if chunks1[0].ID != chunks2[0].ID {
		t.Errorf("ID not deterministic: %s vs %s", chunks1[0].ID, chunks2[0].ID)
	}
	if chunks1[0].ContentHash != chunks2[0].ContentHash {
		t.Errorf("ContentHash not deterministic")
	}
}

func TestExtract_EmbeddingTextContainsFields(t *testing.T) {
	src := []byte("package mypkg\n\n// MyFunc does something.\nfunc MyFunc() {}\n")
	c := NewChunker(fakeRepoID, fakeRepoRoot)
	chunks, err := c.Extract(filepath.Join(fakeRepoRoot, "pkg/foo.go"), src)
	if err != nil {
		t.Fatal(err)
	}
	if len(chunks) == 0 {
		t.Fatal("no chunks")
	}
	et := chunks[0].EmbeddingText
	for _, want := range []string{"Language: Go", "Repository:", "File:", "Package:", "Symbol type:", "Symbol:", "Source:"} {
		if !containsStr(et, want) {
			t.Errorf("embedding text missing %q\n%s", want, et)
		}
	}
}

func TestExtract_LeadingComments(t *testing.T) {
	src := []byte("package p\n\n// MyFunc is awesome.\n// It really is.\nfunc MyFunc() {}\n")
	c := NewChunker(fakeRepoID, fakeRepoRoot)
	chunks, err := c.Extract(filepath.Join(fakeRepoRoot, "f.go"), src)
	if err != nil {
		t.Fatal(err)
	}
	if len(chunks) == 0 {
		t.Fatal("no chunks")
	}
	if !containsStr(chunks[0].EmbeddingText, "MyFunc is awesome") {
		t.Errorf("embedding text should contain leading comment: %s", chunks[0].EmbeddingText)
	}
}

func TestExtract_Interface(t *testing.T) {
	src := []byte("package p\n\ntype Doer interface { Do() error }\n")
	c := NewChunker(fakeRepoID, fakeRepoRoot)
	chunks, err := c.Extract(filepath.Join(fakeRepoRoot, "f.go"), src)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, ch := range chunks {
		if ch.SymbolType == "type" && ch.Symbol == "Doer" {
			found = true
		}
	}
	if !found {
		t.Errorf("interface Doer not found; got %v", symbolList(chunks))
	}
}

func symbolList(chunks []Chunk) []string {
	out := make([]string, len(chunks))
	for i, c := range chunks {
		out[i] = c.Symbol + "(" + c.SymbolType + ")"
	}
	return out
}

func containsStr(s, sub string) bool {
	return len(s) >= len(sub) && func() bool {
		for i := range len(s) - len(sub) + 1 {
			if s[i:i+len(sub)] == sub {
				return true
			}
		}
		return false
	}()
}
