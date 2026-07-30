package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spf13/cobra"

	"github.com/amalimov/local-code-search/internal/config"
	"github.com/amalimov/local-code-search/internal/embed"
	"github.com/amalimov/local-code-search/internal/files"
	"github.com/amalimov/local-code-search/internal/indexer"
	"github.com/amalimov/local-code-search/internal/qdrantstore"
	"github.com/amalimov/local-code-search/internal/search"
)

const (
	mcpMaxSearchLimit   = 20
	mcpDefaultLimit     = 8
	mcpMaxContentLength = 8000
	mcpTruncationMarker = "\n... [truncated]"
)

var mcpCmd = &cobra.Command{
	Use:   "mcp",
	Short: "Run a read/write MCP stdio server for semantic code search",
	Args:  cobra.NoArgs,
	RunE:  runMCP,
}

func init() {
	rootCmd.AddCommand(mcpCmd)
}

func runMCP(cmd *cobra.Command, _ []string) error {
	cfg, err := config.FromViper()
	if err != nil {
		return err
	}

	embedder := embed.NewOllamaClient(cfg.OllamaURL, cfg.EmbedModel, cfg.BatchSize, 120*time.Second)

	store, err := qdrantstore.New(cfg.QdrantHost, cfg.QdrantGRPCPort, cfg.Collection)
	if err != nil {
		return fmt.Errorf("connect to qdrant: %w", err)
	}
	defer store.Close()

	searcher := search.New(embedder, store)

	srv := mcp.NewServer(&mcp.Implementation{
		Name:    "local-code-search",
		Version: "1.0.0",
	}, &mcp.ServerOptions{
		Logger: slog.Default(),
	})

	srv.AddTool(&mcp.Tool{
		Name: "semantic_search",
		Description: "Semantically search an indexed Go repository. " +
			"Returns ranked code declarations matching the natural-language query.",
		InputSchema: json.RawMessage(`{
			"type": "object",
			"required": ["repository_path", "query"],
			"properties": {
				"repository_path": {"type": "string", "description": "Absolute or relative path to the repository root (or any path inside it)."},
				"query":           {"type": "string", "description": "Natural-language description of what you are looking for."},
				"limit":           {"type": "integer", "description": "Maximum results to return (1–20). Default: 8.", "minimum": 1, "maximum": 20},
				"path_prefix":     {"type": "string", "description": "Only return results whose file path starts with this prefix."},
				"symbol_type":     {"type": "string", "description": "Filter by declaration kind: function, method, type, const, or var.", "enum": ["function","method","type","const","var"]},
				"min_score":       {"type": "number", "description": "Minimum cosine similarity score (0.0–1.0). Default: 0."},
				"include_content": {"type": "boolean", "description": "Include the source code in results. Default: true."}
			}
		}`),
	}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return mcpHandleSearch(ctx, req, searcher)
	})

	srv.AddTool(&mcp.Tool{
		Name:        "index_repository",
		Description: "Index or refresh a Go repository. Never modifies repository files.",
		InputSchema: json.RawMessage(`{
			"type": "object",
			"required": ["repository_path"],
			"properties": {
				"repository_path": {"type": "string", "description": "Absolute or relative path to the repository root."}
			}
		}`),
	}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return mcpHandleIndex(ctx, req, embedder, store, cfg)
	})

	srv.AddTool(&mcp.Tool{
		Name:        "repository_status",
		Description: "Check whether a repository has been indexed and how many points are stored.",
		InputSchema: json.RawMessage(`{
			"type": "object",
			"required": ["repository_path"],
			"properties": {
				"repository_path": {"type": "string", "description": "Absolute or relative path to the repository root."}
			}
		}`),
	}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return mcpHandleStatus(ctx, req, store)
	})

	ctx, stop := signal.NotifyContext(cmd.Context(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	slog.Info("starting MCP stdio server", "model", cfg.EmbedModel, "collection", cfg.Collection)
	return srv.Run(ctx, &mcp.StdioTransport{})
}

// --- tool handlers ---

type mcpSearchInput struct {
	RepositoryPath string  `json:"repository_path"`
	Query          string  `json:"query"`
	Limit          int     `json:"limit"`
	PathPrefix     string  `json:"path_prefix"`
	SymbolType     string  `json:"symbol_type"`
	MinScore       float64 `json:"min_score"`
	IncludeContent bool    `json:"include_content"`
}

type mcpSearchResult struct {
	Score      float32 `json:"score"`
	Path       string  `json:"path"`
	StartLine  int     `json:"start_line"`
	EndLine    int     `json:"end_line"`
	Package    string  `json:"package"`
	Symbol     string  `json:"symbol"`
	SymbolType string  `json:"symbol_type"`
	Content    string  `json:"content,omitempty"`
	Truncated  bool    `json:"truncated,omitempty"`
}

func mcpHandleSearch(ctx context.Context, req *mcp.CallToolRequest, searcher *search.Searcher) (*mcp.CallToolResult, error) {
	var in mcpSearchInput
	in.IncludeContent = true
	if err := json.Unmarshal(req.Params.Arguments, &in); err != nil {
		return mcpError("invalid arguments: " + err.Error()), nil
	}
	if strings.TrimSpace(in.RepositoryPath) == "" {
		return mcpError("repository_path is required"), nil
	}
	if strings.TrimSpace(in.Query) == "" {
		return mcpError("query is required"), nil
	}
	if in.Limit <= 0 {
		in.Limit = mcpDefaultLimit
	}
	if in.Limit > mcpMaxSearchLimit {
		in.Limit = mcpMaxSearchLimit
	}

	results, err := searcher.Search(ctx, in.RepositoryPath, in.Query, search.Options{
		Limit:      uint64(in.Limit),
		PathPrefix: in.PathPrefix,
		SymbolType: in.SymbolType,
		MinScore:   float32(in.MinScore),
	})
	if err != nil {
		return mcpError("search failed: " + err.Error()), nil
	}

	out := make([]mcpSearchResult, len(results))
	for i, r := range results {
		c := r.Chunk
		jr := mcpSearchResult{
			Score:      r.Score,
			Path:       c.Path,
			StartLine:  c.StartLine,
			EndLine:    c.EndLine,
			Package:    c.Package,
			Symbol:     c.Symbol,
			SymbolType: c.SymbolType,
		}
		if in.IncludeContent {
			content := c.Content
			if len(content) > mcpMaxContentLength {
				content = content[:mcpMaxContentLength] + mcpTruncationMarker
				jr.Truncated = true
			}
			jr.Content = content
		}
		out[i] = jr
	}

	text, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return mcpError("marshal results: " + err.Error()), nil
	}
	return mcpText(string(text)), nil
}

type mcpIndexInput struct {
	RepositoryPath string `json:"repository_path"`
}

func mcpHandleIndex(ctx context.Context, req *mcp.CallToolRequest, embedder *embed.OllamaClient, store qdrantstore.VectorStore, cfg config.Config) (*mcp.CallToolResult, error) {
	var in mcpIndexInput
	if err := json.Unmarshal(req.Params.Arguments, &in); err != nil {
		return mcpError("invalid arguments: " + err.Error()), nil
	}
	if strings.TrimSpace(in.RepositoryPath) == "" {
		return mcpError("repository_path is required"), nil
	}

	root, err := files.ResolveGitRoot(ctx, in.RepositoryPath)
	if err != nil {
		return mcpError("resolve git root: " + err.Error()), nil
	}

	idx := indexer.New(embedder, store, cfg.EmbedModel, cfg.BatchSize, cfg.MaxFileSize, nil, indexer.SummaryOptions{})
	res, err := idx.Index(ctx, root)
	if err != nil {
		return mcpError("indexing failed: " + err.Error()), nil
	}

	summary := map[string]any{
		"repository":       res.RepositoryID,
		"files_considered": res.FilesConsidered,
		"files_indexed":    res.FilesIndexed,
		"files_skipped":    res.FilesSkipped,
		"chunks_created":   res.ChunksCreated,
		"embed_dimension":  res.EmbedDimension,
		"points_written":   res.PointsWritten,
		"duration_ms":      res.Duration.Milliseconds(),
		"warnings":         res.Warnings,
	}
	text, _ := json.MarshalIndent(summary, "", "  ")
	return mcpText(string(text)), nil
}

type mcpStatusInput struct {
	RepositoryPath string `json:"repository_path"`
}

func mcpHandleStatus(ctx context.Context, req *mcp.CallToolRequest, store qdrantstore.VectorStore) (*mcp.CallToolResult, error) {
	var in mcpStatusInput
	if err := json.Unmarshal(req.Params.Arguments, &in); err != nil {
		return mcpError("invalid arguments: " + err.Error()), nil
	}
	if strings.TrimSpace(in.RepositoryPath) == "" {
		return mcpError("repository_path is required"), nil
	}

	root, err := files.ResolveGitRoot(ctx, in.RepositoryPath)
	if err != nil {
		return mcpError("resolve git root: " + err.Error()), nil
	}
	repoID, err := files.RepositoryID(ctx, root)
	if err != nil {
		return mcpError("repository id: " + err.Error()), nil
	}

	status := map[string]any{
		"repository_id":   repoID,
		"repository_root": root,
		"indexed":         false,
	}
	if qs, ok := store.(*qdrantstore.QdrantStore); ok {
		if count, err := qs.CountByRepository(ctx, repoID); err == nil {
			status["indexed"] = count > 0
			status["point_count"] = count
		}
	}

	text, _ := json.MarshalIndent(status, "", "  ")
	return mcpText(string(text)), nil
}

func mcpText(text string) *mcp.CallToolResult {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text}}}
}

func mcpError(msg string) *mcp.CallToolResult {
	return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: msg}}}
}
