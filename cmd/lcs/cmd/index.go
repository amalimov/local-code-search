package cmd

import (
	"fmt"
	"os"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	"github.com/amalimov/local-code-search/internal/config"
	"github.com/amalimov/local-code-search/internal/embed"
	"github.com/amalimov/local-code-search/internal/files"
	"github.com/amalimov/local-code-search/internal/indexer"
	"github.com/amalimov/local-code-search/internal/qdrantstore"
)

var indexCmd = &cobra.Command{
	Use:   "index <repository-path>",
	Short: "Index a Go repository into Qdrant",
	Args:  cobra.ExactArgs(1),
	RunE:  runIndex,
}

func init() {
	f := indexCmd.Flags()
	f.Int64("max-file-size", config.DefaultMaxFileSize, "max file size in bytes")
	f.StringArray("skip-dir", nil, "directory name to skip (repeatable)")

	must(viper.BindPFlag("max-file-size", f.Lookup("max-file-size")))

	rootCmd.AddCommand(indexCmd)
}

func runIndex(cmd *cobra.Command, args []string) error {
	cfg, err := config.FromViper()
	if err != nil {
		return err
	}

	ctx := cmd.Context()

	root, err := files.ResolveGitRoot(ctx, args[0])
	if err != nil {
		return fmt.Errorf("resolve git root: %w", err)
	}

	embedder := embed.NewOllamaClient(cfg.OllamaURL, cfg.EmbedModel, cfg.BatchSize, 120*time.Second)

	store, err := qdrantstore.New(cfg.QdrantHost, cfg.QdrantGRPCPort, cfg.Collection)
	if err != nil {
		return fmt.Errorf("connect to qdrant: %w", err)
	}
	defer store.Close()

	rawDirs, _ := cmd.Flags().GetStringArray("skip-dir")
	skipDirs := make(map[string]struct{}, len(rawDirs))
	for _, d := range rawDirs {
		skipDirs[d] = struct{}{}
	}

	idx := indexer.New(embedder, store, cfg.EmbedModel, cfg.BatchSize, cfg.MaxFileSize, skipDirs, indexer.SummaryOptions{})

	res, err := idx.Index(ctx, root)
	if err != nil {
		return err
	}

	for _, w := range res.Warnings {
		fmt.Fprintln(os.Stderr, "warning:", w)
	}

	fmt.Printf("Repository:        %s\n", res.RepositoryID)
	fmt.Printf("Files considered:  %d\n", res.FilesConsidered)
	fmt.Printf("Files indexed:     %d\n", res.FilesIndexed)
	fmt.Printf("Files skipped:     %d\n", res.FilesSkipped)
	fmt.Printf("Chunks created:    %d\n", res.ChunksCreated)
	fmt.Printf("Embedding dim:     %d\n", res.EmbedDimension)
	fmt.Printf("Points written:    %d\n", res.PointsWritten)
	fmt.Printf("Duration:          %s\n", res.Duration.Round(time.Millisecond))

	return nil
}
