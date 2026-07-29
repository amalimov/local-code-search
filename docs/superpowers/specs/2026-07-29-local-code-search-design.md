# Local Semantic Code Search — Design Spec

**Date:** 2026-07-29  
**Status:** Approved

---

## Overview

A production-quality but deliberately small local semantic-code-search utility in Go. Three binaries expose a shared core: index Go repositories into a local Qdrant vector store using Ollama embeddings, then query them from the CLI or through an MCP stdio server for Claude Code.

All processing is local. Source code never leaves the machine.

---

## Architecture

```
cmd/
  local-code-index/     # CLI: index or refresh a repository
  local-code-search/    # CLI: query the index
  local-code-mcp/       # MCP stdio server for Claude Code

internal/
  chunk/        # Tree-sitter extraction; Chunk type; embedding text construction; IDs/hashes
  config/       # Env + flag parsing; validation
  embed/        # Ollama HTTP client; Embedder interface
  files/        # Repository root resolution; safe file discovery
  indexer/      # Orchestrates chunk→embed→store pipeline
  qdrantstore/  # Qdrant gRPC client; VectorStore interface
  search/       # Query embedding + Qdrant search + result mapping
```

Dependencies flow inward. `cmd` packages wire components only; no business logic.

---

## Key Interfaces

```go
type Embedder interface {
    Embed(ctx context.Context, inputs []string) ([][]float32, error)
    Probe(ctx context.Context) (dimension uint64, err error)
}

type VectorStore interface {
    EnsureCollection(ctx context.Context, vectorSize uint64) error
    Upsert(ctx context.Context, chunks []EmbeddedChunk) error
    DeleteByRepository(ctx context.Context, repositoryID string) error
    Search(ctx context.Context, query []float32, filter SearchFilter, limit uint64) ([]SearchResult, error)
    Close() error
}
```

---

## Configuration

Environment variables (all have defaults):

| Variable | Default |
|---|---|
| `LOCAL_CODE_OLLAMA_URL` | `http://127.0.0.1:11434` |
| `LOCAL_CODE_EMBED_MODEL` | `embeddinggemma` |
| `LOCAL_CODE_QDRANT_HOST` | `127.0.0.1` |
| `LOCAL_CODE_QDRANT_GRPC_PORT` | `6334` |
| `LOCAL_CODE_QDRANT_COLLECTION` | `local_code_chunks` |

Command-line flags override env values. Configuration is validated before any I/O.

---

## Repository Identity

Precedence:
1. Canonical Git root + normalized `remote.origin.url` (when remote exists)
2. Canonical absolute repository root (fallback)

Git invoked via `exec.CommandContext` with separate args — no shell string construction.

---

## File Discovery

- Resolves Git root from any path inside a repository
- Includes `.go` files only (v1)
- Excludes: `.git/`, `vendor/`, symlinks, files > configurable limit (default 2 MiB)
- Excludes generated files: leading comment contains `Code generated ... DO NOT EDIT.`
- Deterministic lexical order
- Context-aware traversal
- **Not implemented v1:** full `.gitignore` support

---

## Chunking (Tree-sitter)

Extracts per-declaration chunks using the Go grammar:
- `function_declaration`
- `method_declaration`
- `type_declaration` (structs, interfaces)
- `const_declaration`
- `var_declaration`

```go
type Chunk struct {
    ID, RepositoryID, RepositoryRoot string
    Path, Language, Package          string
    Symbol, SymbolType               string
    StartLine, EndLine               int   // 1-based, inclusive
    Content, EmbeddingText           string
    ContentHash                      string
}
```

Methods include receiver in symbol name: `(*InventoryService).Collect`

Very large declarations are indexed as one chunk with a warning (no splitting in v1).

Embedding text format:
```
Language: Go
Repository: <repository-id>
File: internal/example/service.go
Package: example
Symbol type: method
Symbol: (*Service).Run

Comments:
<leading comments, when present>

Source:
<complete source declaration>
```

---

## Chunk IDs and Hashes

- `ContentHash`: SHA-256 of all fields that affect embedding text
- Point ID: deterministic UUID derived from SHA-256 of `repositoryID + relativePath + symbolType + symbol + startLine`
- Same unchanged chunk → same ID across runs

---

## Ollama Embeddings

- `POST /api/embed` with `{"model": "...", "input": [...]}`
- Default batch size: 16
- Configurable HTTP timeout
- Validates: response status, embedding count matches input, all vectors same nonzero dimension
- `Probe()`: embeds a fixed string, returns vector dimension

---

## Qdrant Storage

- gRPC on port 6334
- Cosine distance
- Payload fields: `repository_id`, `repository_root`, `path`, `language`, `package`, `symbol`, `symbol_type`, `start_line`, `end_line`, `content`, `content_hash`, `embedding_model`
- Creates collection if absent; fails clearly if existing collection has incompatible dimension/distance
- Filter by `repository_id`; optionally by `path_prefix` and `symbol_type`
- Batched upserts

### Refresh Strategy (v1 — documented limitation)

1. Parse + embed all files successfully
2. Ensure collection exists
3. Delete all existing points for this repository
4. Upsert new points

Brief gap between delete and upsert is a known limitation. No other repository's points are touched.

---

## Binaries

### `local-code-index <repository-path>`

Flags: `--batch-size`, `--max-file-size`, `--ollama-url`, `--embedding-model`, `--qdrant-host`, `--qdrant-port`, `--collection`, `--verbose`

Outputs summary: repository, files considered/indexed/skipped, chunks created, dimension, points written, duration. Warnings to stderr.

### `local-code-search <repository-path> <query>`

Flags: `--limit` (default 8), `--path-prefix`, `--symbol-type`, `--min-score`, `--json`

Resolves repository identity → embeds query → searches → prints ranked results.

### `local-code-mcp`

Stdio MCP server. stdout = MCP protocol only. All logs → stderr.

Tools (read-only except index_repository which mutates only the vector index, never repository files):

- **`semantic_search`** — required: `repository_path`, `query`; optional: `limit` (max 20, default 8), `path_prefix`, `symbol_type`, `min_score`, `include_content`
- **`index_repository`** — required: `repository_path`; returns indexing summary
- **`repository_status`** — required: `repository_path`; returns point count and metadata

---

## Security

- All paths canonicalized; must exist and be directories
- No symlink following during traversal
- No reading outside resolved repository root
- Git invoked with `exec.CommandContext` and separate args
- No shell string concatenation
- No code execution from indexed repositories

---

## Logging

`log/slog`. Normal and verbose modes. Never log embeddings or complete source content. MCP server logs to stderr.

---

## Tests

Unit tests (no live services required):
- Config parsing (env defaults, flag overrides, validation)
- Repository root and ID resolution
- Generated-file detection
- File exclusion (`.git`, `vendor`, symlinks, size limit, generated)
- Deterministic file ordering
- Tree-sitter extraction: function, method, struct, interface, const, var
- 1-based line ranges
- Receiver-aware method names
- Deterministic chunk IDs and hashes
- Embedding text construction
- Ollama client: success, non-2xx, malformed response, count mismatch (`httptest.Server`)
- Fake VectorStore: indexing flow, search filtering, result mapping
- MCP tool input validation

Integration tests: build tag `integration`, require live Ollama + Qdrant.

---

## Developer Experience

Makefile targets: `build`, `test`, `fmt`, `vet`, `check`, `install`

`install` → `$(go env GOPATH)/bin`

`.gitignore` for Go binaries, build artifacts.

README: architecture, prerequisites, Fedora packages, Ollama model pull, Qdrant with Podman, env vars, build/test, indexing example, search example, Claude Code MCP registration, troubleshooting, limitations, privacy statement.

---

## Out of Scope (v1)

Non-Go languages, HTTP MCP transport, filesystem watching, Git hooks, LLM summaries, caller/reference graphs, file editing, shell execution tools, reranking, web UI, auth, distributed operation.
