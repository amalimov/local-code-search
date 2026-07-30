// internal/summary/ollama_test.go
package summary

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func chatResponseBody(t *testing.T, fs FileSummary) []byte {
	t.Helper()
	content, _ := json.Marshal(fs)
	resp := ollamaChatResponse{
		Message: ollamaMessage{Role: "assistant", Content: string(content)},
		Done:    true,
	}
	b, _ := json.Marshal(resp)
	return b
}

func ollamaTestInput() FileSummaryInput {
	return FileSummaryInput{
		RepositoryID: "testrepo",
		Path:         "internal/auth/validate.go",
		Package:      "auth",
		Source:       "package auth\n\nfunc Validate(token string) bool { return true }\n",
		Symbols:      []SymbolMetadata{{Name: "Validate", Kind: "function", StartLine: 3}},
	}
}

func TestOllamaSummaryClient_Success(t *testing.T) {
	want := FileSummary{
		Purpose:     "Validates JWT tokens for HTTP middleware.",
		SearchTerms: []string{"jwt validation", "token check"},
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/chat" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		w.Write(chatResponseBody(t, want))
	}))
	defer srv.Close()

	client := NewOllamaSummaryClient(srv.URL, "testmodel", "v1", 10*time.Second)
	got, err := client.SummarizeFile(context.Background(), ollamaTestInput())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.Purpose != want.Purpose {
		t.Errorf("purpose: got %q want %q", got.Purpose, want.Purpose)
	}
}

func TestOllamaSummaryClient_Non2xx(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "model not found", http.StatusNotFound)
	}))
	defer srv.Close()
	client := NewOllamaSummaryClient(srv.URL, "testmodel", "v1", 10*time.Second)
	_, err := client.SummarizeFile(context.Background(), ollamaTestInput())
	if err == nil || !strings.Contains(err.Error(), "404") {
		t.Errorf("expected 404 error, got: %v", err)
	}
}

func TestOllamaSummaryClient_MalformedEnvelope(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("not json at all"))
	}))
	defer srv.Close()
	client := NewOllamaSummaryClient(srv.URL, "testmodel", "v1", 10*time.Second)
	_, err := client.SummarizeFile(context.Background(), ollamaTestInput())
	if err == nil {
		t.Fatal("expected error for malformed envelope")
	}
}

func TestOllamaSummaryClient_MalformedSummaryJSON(t *testing.T) {
	// Valid envelope, but message.Content is not a valid FileSummary.
	resp := ollamaChatResponse{
		Message: ollamaMessage{Role: "assistant", Content: `{"purpose": 42}`},
	}
	raw, _ := json.Marshal(resp)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write(raw)
	}))
	defer srv.Close()
	client := NewOllamaSummaryClient(srv.URL, "testmodel", "v1", 10*time.Second)
	_, err := client.SummarizeFile(context.Background(), ollamaTestInput())
	if err == nil {
		t.Fatal("expected error for malformed summary JSON")
	}
}

func TestOllamaSummaryClient_EmptyContent(t *testing.T) {
	resp := ollamaChatResponse{Message: ollamaMessage{Role: "assistant", Content: ""}}
	raw, _ := json.Marshal(resp)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write(raw)
	}))
	defer srv.Close()
	client := NewOllamaSummaryClient(srv.URL, "testmodel", "v1", 10*time.Second)
	_, err := client.SummarizeFile(context.Background(), ollamaTestInput())
	if err == nil || !strings.Contains(err.Error(), "empty content") {
		t.Errorf("expected 'empty content' error, got: %v", err)
	}
}

func TestOllamaSummaryClient_ContextCancellation(t *testing.T) {
	ready := make(chan struct{})
	handlerDone := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(ready)
		select {
		case <-r.Context().Done():
		case <-handlerDone:
		}
	}))
	defer srv.Close()
	ctx, cancel := context.WithCancel(context.Background())
	client := NewOllamaSummaryClient(srv.URL, "testmodel", "v1", 30*time.Second)
	errCh := make(chan error, 1)
	go func() { _, err := client.SummarizeFile(ctx, ollamaTestInput()); errCh <- err }()
	<-ready
	cancel()
	err := <-errCh
	close(handlerDone) // unblock server handler so defer srv.Close() can complete
	if err == nil {
		t.Fatal("expected error on cancellation")
	}
}

func TestOllamaSummaryClient_OversizedResponse(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Write more than maxSummaryResponseSize bytes so the read is truncated
		// and JSON unmarshal fails.
		w.Write([]byte(`{"message":{"role":"assistant","content":"` +
			strings.Repeat("x", maxSummaryResponseSize) + `"}}`))
	}))
	defer srv.Close()
	client := NewOllamaSummaryClient(srv.URL, "testmodel", "v1", 10*time.Second)
	_, err := client.SummarizeFile(context.Background(), ollamaTestInput())
	if err == nil {
		t.Fatal("expected error for oversized response")
	}
}

func TestOllamaSummaryClient_MissingPurpose(t *testing.T) {
	resp := ollamaChatResponse{
		Message: ollamaMessage{Role: "assistant", Content: `{"responsibilities":["does things"]}`},
	}
	raw, _ := json.Marshal(resp)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(raw) }))
	defer srv.Close()
	client := NewOllamaSummaryClient(srv.URL, "testmodel", "v1", 10*time.Second)
	_, err := client.SummarizeFile(context.Background(), ollamaTestInput())
	if err == nil {
		t.Fatal("expected error for missing purpose")
	}
	if !strings.Contains(err.Error(), "purpose") {
		t.Errorf("error should mention 'purpose': %v", err)
	}
}
