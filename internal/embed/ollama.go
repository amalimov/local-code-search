package embed

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

const (
	defaultTimeout      = 120 * time.Second
	maxResponseBodySize = 256 * 1024 * 1024 // 256 MiB
	probeInput          = "local-code-search probe"
)

// OllamaClient implements Embedder against the Ollama HTTP API.
type OllamaClient struct {
	baseURL   string
	model     string
	batchSize int
	client    *http.Client
}

// NewOllamaClient constructs an OllamaClient with sensible defaults.
func NewOllamaClient(baseURL, model string, batchSize int, timeout time.Duration) *OllamaClient {
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	if batchSize <= 0 {
		batchSize = 16
	}
	return &OllamaClient{
		baseURL:   baseURL,
		model:     model,
		batchSize: batchSize,
		client:    &http.Client{Timeout: timeout},
	}
}

type embedRequest struct {
	Model string   `json:"model"`
	Input []string `json:"input"`
}

type embedResponse struct {
	Embeddings [][]float32 `json:"embeddings"`
}

// Embed returns embeddings for all inputs, issuing batched requests to Ollama.
func (c *OllamaClient) Embed(ctx context.Context, inputs []string) ([][]float32, error) {
	if len(inputs) == 0 {
		return nil, nil
	}

	var all [][]float32
	for start := 0; start < len(inputs); start += c.batchSize {
		end := min(start+c.batchSize, len(inputs))
		batch := inputs[start:end]

		vecs, err := c.embedBatch(ctx, batch)
		if err != nil {
			return nil, fmt.Errorf("batch %d–%d: %w", start, end-1, err)
		}
		all = append(all, vecs...)
	}

	if len(all) != len(inputs) {
		return nil, fmt.Errorf("embedding count mismatch: got %d, want %d", len(all), len(inputs))
	}
	return all, nil
}

// Probe embeds a fixed string to discover the model's vector dimension.
func (c *OllamaClient) Probe(ctx context.Context) (uint64, error) {
	vecs, err := c.embedBatch(ctx, []string{probeInput})
	if err != nil {
		return 0, fmt.Errorf("probe %s: %w", c.model, err)
	}
	if len(vecs) == 0 || len(vecs[0]) == 0 {
		return 0, fmt.Errorf("probe returned zero-length vector")
	}
	return uint64(len(vecs[0])), nil
}

func (c *OllamaClient) embedBatch(ctx context.Context, inputs []string) ([][]float32, error) {
	body, err := json.Marshal(embedRequest{Model: c.model, Input: inputs})
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/api/embed", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("POST %s/api/embed: %w", c.baseURL, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return nil, fmt.Errorf("ollama returned HTTP %d: %s", resp.StatusCode, snippet)
	}

	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBodySize))
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}

	var result embedResponse
	if err := json.Unmarshal(raw, &result); err != nil {
		return nil, fmt.Errorf("decode response: %w", err)
	}

	if len(result.Embeddings) != len(inputs) {
		return nil, fmt.Errorf("got %d embeddings for %d inputs", len(result.Embeddings), len(inputs))
	}

	if len(result.Embeddings) > 0 {
		dim := len(result.Embeddings[0])
		if dim == 0 {
			return nil, fmt.Errorf("model returned zero-dimensional vectors")
		}
		for i, v := range result.Embeddings {
			if len(v) != dim {
				return nil, fmt.Errorf("embedding %d has dimension %d, expected %d", i, len(v), dim)
			}
		}
	}

	return result.Embeddings, nil
}
