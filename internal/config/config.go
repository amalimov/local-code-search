package config

import (
	"fmt"
	"os"
	"strconv"
)

const (
	DefaultOllamaURL      = "http://127.0.0.1:11434"
	DefaultEmbedModel     = "embeddinggemma"
	DefaultQdrantHost     = "127.0.0.1"
	DefaultQdrantGRPCPort = 6334
	DefaultCollection     = "local_code_chunks"
	DefaultBatchSize      = 16
	DefaultMaxFileSize    = 2 * 1024 * 1024 // 2 MiB
)

// Config holds all runtime configuration. Populated from environment variables
// with sensible defaults; command-line flags in each binary override individual fields.
type Config struct {
	OllamaURL      string
	EmbedModel     string
	QdrantHost     string
	QdrantGRPCPort int
	Collection     string
	BatchSize      int
	MaxFileSize    int64
	Verbose        bool
}

// Load returns a Config populated from environment variables, falling back to defaults.
func Load() Config {
	return Config{
		OllamaURL:      envOrDefault("LOCAL_CODE_OLLAMA_URL", DefaultOllamaURL),
		EmbedModel:     envOrDefault("LOCAL_CODE_EMBED_MODEL", DefaultEmbedModel),
		QdrantHost:     envOrDefault("LOCAL_CODE_QDRANT_HOST", DefaultQdrantHost),
		QdrantGRPCPort: envIntOrDefault("LOCAL_CODE_QDRANT_GRPC_PORT", DefaultQdrantGRPCPort),
		Collection:     envOrDefault("LOCAL_CODE_QDRANT_COLLECTION", DefaultCollection),
		BatchSize:      DefaultBatchSize,
		MaxFileSize:    DefaultMaxFileSize,
	}
}

// Validate returns an error if the config is invalid.
func (c Config) Validate() error {
	if c.OllamaURL == "" {
		return fmt.Errorf("Ollama URL must not be empty")
	}
	if c.EmbedModel == "" {
		return fmt.Errorf("embedding model must not be empty")
	}
	if c.QdrantHost == "" {
		return fmt.Errorf("Qdrant host must not be empty")
	}
	if c.QdrantGRPCPort <= 0 || c.QdrantGRPCPort > 65535 {
		return fmt.Errorf("invalid Qdrant gRPC port %d: must be 1–65535", c.QdrantGRPCPort)
	}
	if c.Collection == "" {
		return fmt.Errorf("collection name must not be empty")
	}
	if c.BatchSize <= 0 {
		return fmt.Errorf("batch size must be positive, got %d", c.BatchSize)
	}
	if c.MaxFileSize <= 0 {
		return fmt.Errorf("max file size must be positive, got %d", c.MaxFileSize)
	}
	return nil
}

func envOrDefault(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func envIntOrDefault(key string, def int) int {
	if v := os.Getenv(key); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return def
}
