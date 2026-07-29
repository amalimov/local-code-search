package config

import (
	"os"
	"testing"
)

func clearEnv(t *testing.T) {
	t.Helper()
	for _, k := range []string{
		"LOCAL_CODE_OLLAMA_URL",
		"LOCAL_CODE_EMBED_MODEL",
		"LOCAL_CODE_QDRANT_HOST",
		"LOCAL_CODE_QDRANT_GRPC_PORT",
		"LOCAL_CODE_QDRANT_COLLECTION",
	} {
		t.Setenv(k, "")
	}
}

func TestLoad_Defaults(t *testing.T) {
	clearEnv(t)
	cfg := Load()

	if cfg.OllamaURL != DefaultOllamaURL {
		t.Errorf("OllamaURL: got %q, want %q", cfg.OllamaURL, DefaultOllamaURL)
	}
	if cfg.EmbedModel != DefaultEmbedModel {
		t.Errorf("EmbedModel: got %q, want %q", cfg.EmbedModel, DefaultEmbedModel)
	}
	if cfg.QdrantHost != DefaultQdrantHost {
		t.Errorf("QdrantHost: got %q, want %q", cfg.QdrantHost, DefaultQdrantHost)
	}
	if cfg.QdrantGRPCPort != DefaultQdrantGRPCPort {
		t.Errorf("QdrantGRPCPort: got %d, want %d", cfg.QdrantGRPCPort, DefaultQdrantGRPCPort)
	}
	if cfg.Collection != DefaultCollection {
		t.Errorf("Collection: got %q, want %q", cfg.Collection, DefaultCollection)
	}
	if cfg.BatchSize != DefaultBatchSize {
		t.Errorf("BatchSize: got %d, want %d", cfg.BatchSize, DefaultBatchSize)
	}
	if cfg.MaxFileSize != DefaultMaxFileSize {
		t.Errorf("MaxFileSize: got %d, want %d", cfg.MaxFileSize, DefaultMaxFileSize)
	}
}

func TestLoad_EnvOverrides(t *testing.T) {
	clearEnv(t)
	os.Setenv("LOCAL_CODE_OLLAMA_URL", "http://custom:11434")
	os.Setenv("LOCAL_CODE_EMBED_MODEL", "mymodel")
	os.Setenv("LOCAL_CODE_QDRANT_HOST", "10.0.0.1")
	os.Setenv("LOCAL_CODE_QDRANT_GRPC_PORT", "9999")
	os.Setenv("LOCAL_CODE_QDRANT_COLLECTION", "my_collection")

	cfg := Load()

	if cfg.OllamaURL != "http://custom:11434" {
		t.Errorf("OllamaURL: got %q", cfg.OllamaURL)
	}
	if cfg.EmbedModel != "mymodel" {
		t.Errorf("EmbedModel: got %q", cfg.EmbedModel)
	}
	if cfg.QdrantGRPCPort != 9999 {
		t.Errorf("QdrantGRPCPort: got %d", cfg.QdrantGRPCPort)
	}
	if cfg.Collection != "my_collection" {
		t.Errorf("Collection: got %q", cfg.Collection)
	}
}

func TestValidate_Valid(t *testing.T) {
	cfg := Load()
	if err := cfg.Validate(); err != nil {
		t.Errorf("valid config should not error: %v", err)
	}
}

func TestValidate_Errors(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*Config)
	}{
		{"empty OllamaURL", func(c *Config) { c.OllamaURL = "" }},
		{"empty EmbedModel", func(c *Config) { c.EmbedModel = "" }},
		{"empty QdrantHost", func(c *Config) { c.QdrantHost = "" }},
		{"zero port", func(c *Config) { c.QdrantGRPCPort = 0 }},
		{"port too large", func(c *Config) { c.QdrantGRPCPort = 99999 }},
		{"empty collection", func(c *Config) { c.Collection = "" }},
		{"zero batch size", func(c *Config) { c.BatchSize = 0 }},
		{"zero max file size", func(c *Config) { c.MaxFileSize = 0 }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := Config{
				OllamaURL:      "http://localhost:11434",
				EmbedModel:     "model",
				QdrantHost:     "localhost",
				QdrantGRPCPort: 6334,
				Collection:     "col",
				BatchSize:      16,
				MaxFileSize:    1024,
			}
			tt.mutate(&cfg)
			if err := cfg.Validate(); err == nil {
				t.Error("expected error, got nil")
			}
		})
	}
}

func TestEnvInt_InvalidFallsBack(t *testing.T) {
	t.Setenv("LOCAL_CODE_QDRANT_GRPC_PORT", "notanumber")
	cfg := Load()
	if cfg.QdrantGRPCPort != DefaultQdrantGRPCPort {
		t.Errorf("invalid port env should fall back to default, got %d", cfg.QdrantGRPCPort)
	}
}
