package cmd

import (
	"fmt"
	"io"
	"os"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	"github.com/amalimov/local-code-search/internal/config"
	"github.com/amalimov/local-code-search/internal/embed"
	"github.com/amalimov/local-code-search/internal/files"
	"github.com/amalimov/local-code-search/internal/indexer"
	"github.com/amalimov/local-code-search/internal/qdrantstore"
	"github.com/amalimov/local-code-search/internal/summary"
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
	f.Bool("show-progress", false, "print per-file indexing progress to stderr")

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

	var summaryOpts indexer.SummaryOptions
	if cfg.SummaryEnabled {
		summaryOpts = indexer.SummaryOptions{
			Enabled:       true,
			Summarizer:    summary.NewOllamaSummaryClient(cfg.OllamaURL, cfg.SummaryModel, cfg.SummaryPromptVersion, cfg.SummaryTimeout),
			Model:         cfg.SummaryModel,
			PromptVersion: cfg.SummaryPromptVersion,
			Concurrency:   cfg.SummaryConcurrency,
			MaxFileSize:   cfg.SummaryMaxFileSize,
		}
	}

	idx := indexer.New(embedder, store, cfg.EmbedModel, cfg.BatchSize, cfg.MaxFileSize, skipDirs, summaryOpts)
	if showProgress, _ := cmd.Flags().GetBool("show-progress"); showProgress {
		idx.WithProgress(newProgressPrinter(os.Stderr))
	}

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
	if cfg.SummaryEnabled {
		fmt.Printf("\nFile summaries:\n")
		fmt.Printf("  Model:             %s\n", res.SummaryModel)
		fmt.Printf("  Prompt version:    %s\n", res.SummaryPromptVersion)
		fmt.Printf("  Eligible files:    %d\n", res.FilesEligibleForSummary)
		fmt.Printf("  Summaries reused:  %d\n", res.SummariesReused)
		fmt.Printf("  Generated:         %d\n", res.SummariesGenerated)
		fmt.Printf("  Skipped:           %d\n", res.SummariesSkipped)
		fmt.Printf("  Failures:          %d\n", res.SummaryFailures)
		fmt.Printf("  Points written:    %d\n", res.SummaryPointsWritten)
		fmt.Printf("  Duration:          %s\n", res.SummaryDuration.Round(time.Millisecond))
	}

	return nil
}

func newProgressPrinter(w io.Writer) indexer.ProgressFunc {
	return func(e indexer.ProgressEvent) {
		if !e.Done {
			fmt.Fprintf(w, "%-12s [%3d/%3d]  %s\n",
				e.Stage, e.Completed, e.Total, e.Path)
			return
		}
		switch {
		case e.Reused:
			fmt.Fprintf(w, "%-12s [%3d/%3d]  %s  (reused | total: %s)\n",
				e.Stage, e.Completed, e.Total, e.Path, fmtDur(e.TotalElapsed))
		case e.Failed:
			fmt.Fprintf(w, "%-12s [%3d/%3d]  %s  (failed | total: %s)\n",
				e.Stage, e.Completed, e.Total, e.Path, fmtDur(e.TotalElapsed))
		default:
			fmt.Fprintf(w, "%-12s [%3d/%3d]  %s  (%s | total: %s)\n",
				e.Stage, e.Completed, e.Total, e.Path,
				fmtDur(e.FileDuration), fmtDur(e.TotalElapsed))
		}
	}
}

func fmtDur(d time.Duration) string {
	if d < time.Second {
		return fmt.Sprintf("%dms", d.Milliseconds())
	}
	return fmt.Sprintf("%.1fs", d.Seconds())
}
