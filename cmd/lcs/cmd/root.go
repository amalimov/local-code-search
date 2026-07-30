package cmd

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/joho/godotenv"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	"github.com/amalimov/local-code-search/internal/config"
)

var cfgFile string

var rootCmd = &cobra.Command{
	Use:          "lcs",
	Short:        "Semantic code search for local Go repositories",
	SilenceUsage: true,
}

func Execute() {
	if err := rootCmd.Execute(); err != nil {
		os.Exit(1)
	}
}

func init() {
	cobra.OnInitialize(initConfig)

	pf := rootCmd.PersistentFlags()
	pf.StringVar(&cfgFile, "config", "", "path to a .env file (overrides auto-detected locations)")
	pf.String("ollama-url", config.DefaultOllamaURL, "Ollama base URL")
	pf.String("embedding-model", config.DefaultEmbedModel, "Ollama embedding model")
	pf.String("qdrant-host", config.DefaultQdrantHost, "Qdrant host")
	pf.Int("qdrant-port", config.DefaultQdrantGRPCPort, "Qdrant gRPC port")
	pf.String("collection", config.DefaultCollection, "Qdrant collection name")
	pf.Int("batch-size", config.DefaultBatchSize, "embedding batch size")
	pf.Bool("verbose", false, "verbose logging")
	pf.Bool("summaries", config.DefaultSummaryEnabled, "enable LLM file summaries")
	pf.String("summary-model", config.DefaultSummaryModel, "Ollama model for file summarization")
	pf.Duration("summary-timeout", config.DefaultSummaryTimeout, "per-file summary timeout")
	pf.Int64("summary-max-file-size", config.DefaultSummaryMaxFileSize, "max file size for summary (bytes)")
	pf.Int("summary-concurrency", config.DefaultSummaryConcurrency, "max concurrent summary requests")

	viper.SetDefault("ollama-url", config.DefaultOllamaURL)
	viper.SetDefault("embedding-model", config.DefaultEmbedModel)
	viper.SetDefault("qdrant-host", config.DefaultQdrantHost)
	viper.SetDefault("qdrant-port", config.DefaultQdrantGRPCPort)
	viper.SetDefault("collection", config.DefaultCollection)
	viper.SetDefault("batch-size", config.DefaultBatchSize)
	viper.SetDefault("max-file-size", config.DefaultMaxFileSize)
	viper.SetDefault("summary-enabled", config.DefaultSummaryEnabled)
	viper.SetDefault("summary-model", config.DefaultSummaryModel)
	viper.SetDefault("summary-timeout", config.DefaultSummaryTimeout.String())
	viper.SetDefault("summary-max-file-size", config.DefaultSummaryMaxFileSize)
	viper.SetDefault("summary-concurrency", config.DefaultSummaryConcurrency)
	viper.SetDefault("summary-prompt-version", config.DefaultSummaryPromptVersion)

	must(viper.BindPFlag("ollama-url", pf.Lookup("ollama-url")))
	must(viper.BindPFlag("embedding-model", pf.Lookup("embedding-model")))
	must(viper.BindPFlag("qdrant-host", pf.Lookup("qdrant-host")))
	must(viper.BindPFlag("qdrant-port", pf.Lookup("qdrant-port")))
	must(viper.BindPFlag("collection", pf.Lookup("collection")))
	must(viper.BindPFlag("batch-size", pf.Lookup("batch-size")))
	must(viper.BindPFlag("verbose", pf.Lookup("verbose")))
	must(viper.BindPFlag("summary-enabled", pf.Lookup("summaries")))
	must(viper.BindPFlag("summary-model", pf.Lookup("summary-model")))
	must(viper.BindPFlag("summary-timeout", pf.Lookup("summary-timeout")))
	must(viper.BindPFlag("summary-max-file-size", pf.Lookup("summary-max-file-size")))
	must(viper.BindPFlag("summary-concurrency", pf.Lookup("summary-concurrency")))
}

func initConfig() {
	must(viper.BindEnv("ollama-url", "LOCAL_CODE_OLLAMA_URL"))
	must(viper.BindEnv("embedding-model", "LOCAL_CODE_EMBED_MODEL"))
	must(viper.BindEnv("qdrant-host", "LOCAL_CODE_QDRANT_HOST"))
	must(viper.BindEnv("qdrant-port", "LOCAL_CODE_QDRANT_GRPC_PORT"))
	must(viper.BindEnv("collection", "LOCAL_CODE_QDRANT_COLLECTION"))
	must(viper.BindEnv("batch-size", "LOCAL_CODE_BATCH_SIZE"))
	must(viper.BindEnv("max-file-size", "LOCAL_CODE_MAX_FILE_SIZE"))
	must(viper.BindEnv("summary-enabled", "LOCAL_CODE_SUMMARY_ENABLED"))
	must(viper.BindEnv("summary-model", "LOCAL_CODE_SUMMARY_MODEL"))
	must(viper.BindEnv("summary-timeout", "LOCAL_CODE_SUMMARY_TIMEOUT"))
	must(viper.BindEnv("summary-max-file-size", "LOCAL_CODE_SUMMARY_MAX_FILE_SIZE"))
	must(viper.BindEnv("summary-concurrency", "LOCAL_CODE_SUMMARY_MAX_CONCURRENCY"))
	must(viper.BindEnv("summary-prompt-version", "LOCAL_CODE_SUMMARY_PROMPT_VERSION"))

	// Load a .env file; its values override existing env vars via Overload.
	// Search order: --config flag → XDG config dir → binary directory.
	if path := resolveEnvFile(); path != "" {
		if err := godotenv.Overload(path); err != nil {
			fmt.Fprintf(os.Stderr, "warning: %s: %v\n", path, err)
		}
	}

	level := slog.LevelInfo
	if viper.GetBool("verbose") {
		level = slog.LevelDebug
	}
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level})))
}

// resolveEnvFile returns the path of the first .env file found, or "".
func resolveEnvFile() string {
	if cfgFile != "" {
		return cfgFile
	}

	// $XDG_CONFIG_HOME/local-code-search/.env, falling back to ~/.config per XDG spec.
	xdgBase := os.Getenv("XDG_CONFIG_HOME")
	if xdgBase == "" {
		xdgBase = filepath.Join(os.Getenv("HOME"), ".config")
	}
	if p := filepath.Join(xdgBase, "local-code-search", ".env"); fileExists(p) {
		return p
	}

	// Directory of the running binary.
	if exe, err := os.Executable(); err == nil {
		if p := filepath.Join(filepath.Dir(exe), ".env"); fileExists(p) {
			return p
		}
	}

	return ""
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func must(err error) {
	if err != nil {
		panic(err)
	}
}
