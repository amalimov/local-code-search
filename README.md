# local-code-search

Local semantic code search for Go repositories using [Ollama](https://ollama.ai/) embeddings and [Qdrant](https://qdrant.tech/), exposed to Claude Code via MCP.

Source code is sent **only to locally configured Ollama and Qdrant endpoints** — nothing leaves the machine.

---

## Architecture

```
lcs index   ─┐
lcs search   ├── internal/indexer ── internal/chunk  (Tree-sitter)
lcs mcp     ─┘                    ├── internal/embed  (Ollama HTTP)
                                   └── internal/qdrantstore (Qdrant gRPC)
```

A single `lcs` binary with three subcommands shares a set of internal packages:

| Package | Responsibility |
|---|---|
| `internal/config` | Viper-based configuration |
| `internal/files` | Git root resolution, safe file traversal |
| `internal/chunk` | Tree-sitter extraction, embedding text, deterministic IDs |
| `internal/embed` | Ollama `/api/embed` HTTP client |
| `internal/qdrantstore` | Qdrant gRPC client and `VectorStore` interface |
| `internal/indexer` | Parse → embed → store pipeline |
| `internal/search` | Query embedding + Qdrant search |

---

## Prerequisites

### Fedora packages

```bash
sudo dnf install git gcc golang
```

### Ollama

```bash
# Install Ollama
curl -fsSL https://ollama.ai/install.sh | sh

# Pull the embedding model
ollama pull embeddinggemma
```

### Qdrant with Podman

```bash
podman run -d --name qdrant \
  -p 6333:6333 -p 6334:6334 \
  -v qdrant_storage:/qdrant/storage \
  docker.io/qdrant/qdrant:latest
```

---

## Configuration

Configuration is read from three sources in priority order (highest first):

1. **CLI flags** — when explicitly passed on the command line
2. **`.env` file** — overrides environment variables; searched in order:
   - path given via `--config`
   - `$XDG_CONFIG_HOME/local-code-search/.env` (falls back to `~/.config/local-code-search/.env`)
   - directory of the `lcs` binary
3. **Environment variables**

### Environment variables

| Variable | Default | Description |
|---|---|---|
| `LOCAL_CODE_OLLAMA_URL` | `http://127.0.0.1:11434` | Ollama base URL |
| `LOCAL_CODE_EMBED_MODEL` | `embeddinggemma` | Embedding model name |
| `LOCAL_CODE_QDRANT_HOST` | `127.0.0.1` | Qdrant host |
| `LOCAL_CODE_QDRANT_GRPC_PORT` | `6334` | Qdrant gRPC port |
| `LOCAL_CODE_QDRANT_COLLECTION` | `local_code_chunks` | Qdrant collection name |
| `LOCAL_CODE_BATCH_SIZE` | `16` | Embedding batch size |
| `LOCAL_CODE_MAX_FILE_SIZE` | `2097152` | Max file size in bytes |

### Example `.env` file

```dotenv
LOCAL_CODE_OLLAMA_URL=http://127.0.0.1:11434
LOCAL_CODE_EMBED_MODEL=embeddinggemma
LOCAL_CODE_QDRANT_HOST=127.0.0.1
LOCAL_CODE_QDRANT_GRPC_PORT=6334
LOCAL_CODE_QDRANT_COLLECTION=local_code_chunks
```

---

## Build and test

```bash
# Build (outputs binary to ./bin/lcs)
make build

# Run all unit tests (no Ollama or Qdrant required)
make test

# Format, vet, test
make check

# Install lcs to $(go env GOPATH)/bin
make install
```

---

## Indexing a repository

```bash
lcs index /path/to/my-go-project
```

With options:

```bash
lcs index \
  --batch-size 32 \
  --skip-dir testdata \
  --skip-dir internal/gen \
  --verbose \
  /path/to/my-go-project
```

Example output:

```
Repository:        /home/user/my-go-project:github.com/user/my-go-project
Files considered:  142
Files indexed:     138
Files skipped:     4
Chunks created:    1847
Embedding dim:     2048
Points written:    1847
Duration:          34.2s
```

---

## CLI search

```bash
lcs search /path/to/my-go-project "where is the HTTP timeout configured"
```

With filters:

```bash
lcs search \
  --limit 5 \
  --path-prefix internal/ \
  --symbol-type function \
  --min-score 0.3 \
  /path/to/my-go-project \
  "retry logic for failed requests"
```

JSON output:

```bash
lcs search --json /path/to/my-go-project "database connection pool" | jq '.[].symbol'
```

---

## Claude Code MCP registration

Install the binary first:

```bash
make install
```

Register the MCP server:

```bash
claude mcp add \
  --transport stdio \
  --scope user \
  local-code-search \
  -- $(go env GOPATH)/bin/lcs mcp
```

Configuration is picked up from the `.env` file or environment variables automatically. To override at registration time, pass `--env` flags:

```bash
claude mcp add \
  --transport stdio \
  --scope user \
  --env LOCAL_CODE_EMBED_MODEL=embeddinggemma \
  local-code-search \
  -- $(go env GOPATH)/bin/lcs mcp
```

Verify registration:

```bash
claude mcp list
claude mcp get local-code-search
```

Inside Claude Code, run `/mcp` to see connected servers and available tools.

### Available MCP tools

| Tool | Description |
|---|---|
| `semantic_search` | Semantic search over an indexed repository |
| `index_repository` | Index or refresh a repository |
| `repository_status` | Check indexed point count |

---

## Troubleshooting

### Ollama

```bash
# Check Ollama is running
curl http://127.0.0.1:11434/api/tags

# Verify the embedding model is available
ollama list | grep embeddinggemma

# Test embedding directly
curl -s -X POST http://127.0.0.1:11434/api/embed \
  -d '{"model":"embeddinggemma","input":["hello"]}' | jq '.embeddings[0] | length'
```

### Qdrant

```bash
# Check Qdrant is running
curl http://127.0.0.1:6333/collections

# List collections
curl http://127.0.0.1:6333/collections | jq '.result.collections'
```

### Common errors

| Error | Cause | Fix |
|---|---|---|
| `not a git repository` | Path is not inside a Git repo | Index a directory that has a `.git` folder |
| `collection has vector size N, model requires M` | Re-pulled model with different dimensions | Delete the collection and re-index |
| `probe returned zero-length vector` | Embedding model not loaded in Ollama | Run `ollama pull embeddinggemma` |
| `connect to qdrant` | Qdrant not reachable on port 6334 | Check `podman ps` and firewall |

---

## Current limitations

- **Go only**: only `.go` files are indexed. Other languages are not supported in v1.
- **No `.gitignore` support**: only `.git/` and `vendor/` directories are excluded automatically (plus any directories named with `--skip-dir`).
- **Non-atomic refresh**: indexing a repository deletes all its existing points before upserting the new ones. A crash between these steps leaves the repository unindexed until the next successful run. Other repositories are unaffected.
- **No incremental indexing**: every index run re-embeds all files.
- **No HTTP MCP transport**: only stdio is supported.

---

## Privacy

Source code chunks are sent to the locally configured Ollama embedding endpoint (`LOCAL_CODE_OLLAMA_URL`) only. Vector embeddings are stored in the locally running Qdrant instance (`LOCAL_CODE_QDRANT_HOST`). Neither Ollama nor Qdrant are cloud services in the default configuration — all data stays on your machine.
