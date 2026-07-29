// Package embed provides the Embedder interface and an Ollama implementation.
package embed

import "context"

// Embedder converts text inputs to float32 vectors.
type Embedder interface {
	// Embed returns one vector per input string. The slice lengths are equal.
	Embed(ctx context.Context, inputs []string) ([][]float32, error)

	// Probe embeds a short fixed string and returns the vector dimension.
	// Use this to discover the model's output dimension before creating a
	// Qdrant collection.
	Probe(ctx context.Context) (uint64, error)
}
