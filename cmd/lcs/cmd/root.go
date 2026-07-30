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

	viper.SetDefault("ollama-url", config.DefaultOllamaURL)
	viper.SetDefault("embedding-model", config.DefaultEmbedModel)
	viper.SetDefault("qdrant-host", config.DefaultQdrantHost)
	viper.SetDefault("qdrant-port", config.DefaultQdrantGRPCPort)
	viper.SetDefault("collection", config.DefaultCollection)
	viper.SetDefault("batch-size", config.DefaultBatchSize)
	viper.SetDefault("max-file-size", config.DefaultMaxFileSize)

	must(viper.BindPFlag("ollama-url", pf.Lookup("ollama-url")))
	must(viper.BindPFlag("embedding-model", pf.Lookup("embedding-model")))
	must(viper.BindPFlag("qdrant-host", pf.Lookup("qdrant-host")))
	must(viper.BindPFlag("qdrant-port", pf.Lookup("qdrant-port")))
	must(viper.BindPFlag("collection", pf.Lookup("collection")))
	must(viper.BindPFlag("batch-size", pf.Lookup("batch-size")))
	must(viper.BindPFlag("verbose", pf.Lookup("verbose")))
}

func initConfig() {
	must(viper.BindEnv("ollama-url", "LOCAL_CODE_OLLAMA_URL"))
	must(viper.BindEnv("embedding-model", "LOCAL_CODE_EMBED_MODEL"))
	must(viper.BindEnv("qdrant-host", "LOCAL_CODE_QDRANT_HOST"))
	must(viper.BindEnv("qdrant-port", "LOCAL_CODE_QDRANT_GRPC_PORT"))
	must(viper.BindEnv("collection", "LOCAL_CODE_QDRANT_COLLECTION"))
	must(viper.BindEnv("batch-size", "LOCAL_CODE_BATCH_SIZE"))
	must(viper.BindEnv("max-file-size", "LOCAL_CODE_MAX_FILE_SIZE"))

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
