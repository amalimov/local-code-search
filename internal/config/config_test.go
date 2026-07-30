package config

import "testing"

func validConfig() Config {
	return Config{
		OllamaURL:      "http://localhost:11434",
		EmbedModel:     "model",
		QdrantHost:     "localhost",
		QdrantGRPCPort: 6334,
		Collection:     "col",
		BatchSize:      16,
		MaxFileSize:    1024,
		// SummaryEnabled is false by default in test, so summary fields aren't validated.
	}
}

func TestValidate_Valid(t *testing.T) {
	if err := validConfig().Validate(); err != nil {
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
		{"summary concurrency zero", func(c *Config) {
			c.SummaryEnabled = true
			c.SummaryModel = "mymodel"
			c.SummaryConcurrency = 0
			c.SummaryMaxFileSize = 1024
			c.SummaryPromptVersion = "v1"
		}},
		{"summary bad prompt version", func(c *Config) {
			c.SummaryEnabled = true
			c.SummaryModel = "mymodel"
			c.SummaryConcurrency = 1
			c.SummaryMaxFileSize = 1024
			c.SummaryPromptVersion = "v99"
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := validConfig()
			tt.mutate(&cfg)
			if err := cfg.Validate(); err == nil {
				t.Error("expected error, got nil")
			}
		})
	}
}
