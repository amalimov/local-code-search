package config

import (
	"fmt"

	"github.com/spf13/viper"
)

const (
	DefaultOllamaURL      = "http://127.0.0.1:11434"
	DefaultEmbedModel     = "embeddinggemma"
	DefaultQdrantHost     = "127.0.0.1"
	DefaultQdrantGRPCPort = 6334
	DefaultCollection     = "local_code_chunks"
	DefaultBatchSize      = 16
	DefaultMaxFileSize    = int64(2 * 1024 * 1024)
)

// Config holds all runtime configuration.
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

// FromViper builds a Config from the current Viper state and validates it.
func FromViper() (Config, error) {
	c := Config{
		OllamaURL:      viper.GetString("ollama-url"),
		EmbedModel:     viper.GetString("embedding-model"),
		QdrantHost:     viper.GetString("qdrant-host"),
		QdrantGRPCPort: viper.GetInt("qdrant-port"),
		Collection:     viper.GetString("collection"),
		BatchSize:      viper.GetInt("batch-size"),
		MaxFileSize:    viper.GetInt64("max-file-size"),
		Verbose:        viper.GetBool("verbose"),
	}
	if err := c.Validate(); err != nil {
		return Config{}, err
	}
	return c, nil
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
