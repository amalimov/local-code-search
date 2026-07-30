// internal/summary/ollama.go
package summary

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

const maxSummaryResponseSize = 8 * 1024 * 1024 // 8 MiB

// OllamaSummaryClient implements FileSummarizer using Ollama's /api/chat endpoint.
type OllamaSummaryClient struct {
	baseURL       string
	model         string
	promptVersion string
	client        *http.Client
}

func NewOllamaSummaryClient(baseURL, model, promptVersion string, timeout time.Duration) *OllamaSummaryClient {
	if timeout <= 0 {
		timeout = 5 * time.Minute
	}
	return &OllamaSummaryClient{
		baseURL:       baseURL,
		model:         model,
		promptVersion: promptVersion,
		client:        &http.Client{Timeout: timeout},
	}
}

type ollamaChatRequest struct {
	Model    string          `json:"model"`
	Stream   bool            `json:"stream"`
	Format   string          `json:"format"`
	Messages []ollamaMessage `json:"messages"`
}

type ollamaMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type ollamaChatResponse struct {
	Message ollamaMessage `json:"message"`
	Done    bool          `json:"done"`
}

func (c *OllamaSummaryClient) SummarizeFile(ctx context.Context, input FileSummaryInput) (FileSummary, error) {
	systemPrompt, err := SystemPrompt(c.promptVersion)
	if err != nil {
		return FileSummary{}, err
	}

	body, err := json.Marshal(ollamaChatRequest{
		Model:  c.model,
		Stream: false,
		Format: "json",
		Messages: []ollamaMessage{
			{Role: "system", Content: systemPrompt},
			{Role: "user", Content: BuildUserPrompt(input)},
		},
	})
	if err != nil {
		return FileSummary{}, fmt.Errorf("marshal request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/api/chat", bytes.NewReader(body))
	if err != nil {
		return FileSummary{}, fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.client.Do(req)
	if err != nil {
		return FileSummary{}, fmt.Errorf("POST %s/api/chat [model=%s, file=%s]: %w",
			c.baseURL, c.model, input.Path, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return FileSummary{}, fmt.Errorf("ollama HTTP %d for %s: %s",
			resp.StatusCode, input.Path, snippet)
	}

	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxSummaryResponseSize))
	if err != nil {
		return FileSummary{}, fmt.Errorf("read response for %s: %w", input.Path, err)
	}

	var chatResp ollamaChatResponse
	if err := json.Unmarshal(raw, &chatResp); err != nil {
		return FileSummary{}, fmt.Errorf("decode ollama response for %s: %w", input.Path, err)
	}

	if chatResp.Message.Content == "" {
		return FileSummary{}, fmt.Errorf("ollama returned empty content for %s [model=%s]",
			input.Path, c.model)
	}

	var fs FileSummary
	if err := json.Unmarshal([]byte(chatResp.Message.Content), &fs); err != nil {
		return FileSummary{}, fmt.Errorf("parse summary JSON for %s [model=%s]: %w",
			input.Path, c.model, err)
	}

	return NormalizeSummary(fs)
}
