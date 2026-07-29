package embed

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func makeServer(t *testing.T, handler http.HandlerFunc) (*httptest.Server, *OllamaClient) {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	client := NewOllamaClient(srv.URL, "testmodel", 4, 0)
	return srv, client
}

func TestEmbed_Success(t *testing.T) {
	const wantDim = 3
	inputs := []string{"hello", "world"}

	_, client := makeServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/embed" {
			http.Error(w, "wrong path", http.StatusNotFound)
			return
		}
		var req embedRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		vecs := make([][]float32, len(req.Input))
		for i := range vecs {
			vecs[i] = []float32{float32(i), 0.5, 1.0}
		}
		json.NewEncoder(w).Encode(embedResponse{Embeddings: vecs})
	})

	vecs, err := client.Embed(context.Background(), inputs)
	if err != nil {
		t.Fatalf("Embed: %v", err)
	}
	if len(vecs) != len(inputs) {
		t.Errorf("got %d vectors, want %d", len(vecs), len(inputs))
	}
	for i, v := range vecs {
		if len(v) != wantDim {
			t.Errorf("vector %d: dim=%d, want %d", i, len(v), wantDim)
		}
	}
}

func TestEmbed_Non200(t *testing.T) {
	_, client := makeServer(t, func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "model not found", http.StatusNotFound)
	})
	_, err := client.Embed(context.Background(), []string{"test"})
	if err == nil {
		t.Error("expected error for non-200 response")
	}
}

func TestEmbed_MalformedJSON(t *testing.T) {
	_, client := makeServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("not json"))
	})
	_, err := client.Embed(context.Background(), []string{"test"})
	if err == nil {
		t.Error("expected error for malformed JSON")
	}
}

func TestEmbed_CountMismatch(t *testing.T) {
	_, client := makeServer(t, func(w http.ResponseWriter, r *http.Request) {
		// Return fewer embeddings than requested.
		json.NewEncoder(w).Encode(embedResponse{
			Embeddings: [][]float32{{1, 2, 3}},
		})
	})
	_, err := client.Embed(context.Background(), []string{"a", "b", "c"})
	if err == nil {
		t.Error("expected error for embedding count mismatch")
	}
}

func TestEmbed_ZeroDimension(t *testing.T) {
	_, client := makeServer(t, func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(embedResponse{
			Embeddings: [][]float32{{}},
		})
	})
	_, err := client.Embed(context.Background(), []string{"test"})
	if err == nil {
		t.Error("expected error for zero-dimension vector")
	}
}

func TestEmbed_BatchingCombinesResults(t *testing.T) {
	callCount := 0
	_, client := makeServer(t, func(w http.ResponseWriter, r *http.Request) {
		callCount++
		var req embedRequest
		json.NewDecoder(r.Body).Decode(&req)
		vecs := make([][]float32, len(req.Input))
		for i := range vecs {
			vecs[i] = []float32{1, 2, 3}
		}
		json.NewEncoder(w).Encode(embedResponse{Embeddings: vecs})
	})

	// batchSize=4, send 9 inputs → 3 batches
	inputs := make([]string, 9)
	for i := range inputs {
		inputs[i] = "input"
	}
	vecs, err := client.Embed(context.Background(), inputs)
	if err != nil {
		t.Fatalf("Embed: %v", err)
	}
	if len(vecs) != 9 {
		t.Errorf("want 9 results, got %d", len(vecs))
	}
	if callCount != 3 {
		t.Errorf("want 3 HTTP calls (batches), got %d", callCount)
	}
}

func TestProbe_ReturnsDimension(t *testing.T) {
	_, client := makeServer(t, func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(embedResponse{
			Embeddings: [][]float32{{0.1, 0.2, 0.3, 0.4}},
		})
	})
	dim, err := client.Probe(context.Background())
	if err != nil {
		t.Fatalf("Probe: %v", err)
	}
	if dim != 4 {
		t.Errorf("want dim=4, got %d", dim)
	}
}

func TestEmbed_Empty(t *testing.T) {
	_, client := makeServer(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("should not call server for empty input")
	})
	vecs, err := client.Embed(context.Background(), nil)
	if err != nil {
		t.Fatalf("Embed nil: %v", err)
	}
	if len(vecs) != 0 {
		t.Errorf("want empty result, got %d", len(vecs))
	}
}
