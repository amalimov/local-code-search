package cmd

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/amalimov/local-code-search/internal/config"
	"github.com/amalimov/local-code-search/internal/embed"
	"github.com/amalimov/local-code-search/internal/qdrantstore"
	"github.com/amalimov/local-code-search/internal/search"
)

var searchCmd = &cobra.Command{
	Use:   "search <repository-path> <query>",
	Short: "Semantic search over an indexed Go repository",
	Args:  cobra.ExactArgs(2),
	RunE:  runSearch,
}

func init() {
	f := searchCmd.Flags()
	f.Int("limit", 8, "max results (1–100)")
	f.String("path-prefix", "", "filter by file path prefix")
	f.String("symbol-type", "", "filter by symbol kind: function|method|type|const|var")
	f.Float64("min-score", 0.0, "minimum cosine similarity score")
	f.Bool("json", false, "output results as JSON")
	f.StringArray("document-type", nil, "filter by document type: source_symbol, file_summary (repeatable; default: both)")

	rootCmd.AddCommand(searchCmd)
}

func runSearch(cmd *cobra.Command, args []string) error {
	cfg, err := config.FromViper()
	if err != nil {
		return err
	}

	limit, _ := cmd.Flags().GetInt("limit")
	if limit < 1 || limit > 100 {
		return fmt.Errorf("--limit must be between 1 and 100")
	}
	pathPrefix, _ := cmd.Flags().GetString("path-prefix")
	symbolType, _ := cmd.Flags().GetString("symbol-type")
	minScore, _ := cmd.Flags().GetFloat64("min-score")
	asJSON, _ := cmd.Flags().GetBool("json")
	docTypes, _ := cmd.Flags().GetStringArray("document-type")
	for _, dt := range docTypes {
		if dt != "source_symbol" && dt != "file_summary" {
			return fmt.Errorf("invalid document type %q: must be source_symbol or file_summary", dt)
		}
	}

	ctx := cmd.Context()
	embedder := embed.NewOllamaClient(cfg.OllamaURL, cfg.EmbedModel, cfg.BatchSize, 60*time.Second)

	store, err := qdrantstore.New(cfg.QdrantHost, cfg.QdrantGRPCPort, cfg.Collection)
	if err != nil {
		return fmt.Errorf("connect to qdrant: %w", err)
	}
	defer store.Close()

	results, err := search.New(embedder, store).Search(ctx, args[0], args[1], search.Options{
		Limit:         uint64(limit),
		PathPrefix:    pathPrefix,
		SymbolType:    symbolType,
		MinScore:      float32(minScore),
		DocumentTypes: docTypes,
	})
	if err != nil {
		return err
	}

	if asJSON {
		return json.NewEncoder(cmd.OutOrStdout()).Encode(results)
	}

	if len(results) == 0 {
		fmt.Fprintln(cmd.OutOrStdout(), "no results found")
		return nil
	}

	out := cmd.OutOrStdout()
	for i, r := range results {
		c := r.Chunk
		if i > 0 {
			fmt.Fprintln(out, strings.Repeat("─", 60))
		}
		switch c.EffectiveDocumentType() {
		case "file_summary":
			fmt.Fprintf(out, "score:  %.4f\n", r.Score)
			fmt.Fprintf(out, "path:   %s  [generated file summary]\n", c.Path)
			if c.Package != "" {
				fmt.Fprintf(out, "package: %s\n", c.Package)
			}
			if c.SummaryModel != "" {
				fmt.Fprintf(out, "model:  %s\n", c.SummaryModel)
			}
			if c.Content != "" {
				fmt.Fprintln(out)
				fmt.Fprintln(out, c.Content)
			}
		default:
			fmt.Fprintf(out, "score:  %.4f\n", r.Score)
			fmt.Fprintf(out, "path:   %s:%d-%d\n", c.Path, c.StartLine, c.EndLine)
			fmt.Fprintf(out, "symbol: %s %s\n", c.SymbolType, c.Symbol)
			if c.Content != "" {
				fmt.Fprintln(out)
				fmt.Fprintln(out, c.Content)
			}
		}
	}
	return nil
}
