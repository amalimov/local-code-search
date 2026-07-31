# local-code-search

Semantic code search for Go repositories, running entirely on local infrastructure. It parses Go source into declaration-level chunks, embeds them with Ollama, stores the vectors in Qdrant, and answers natural-language queries with ranked results.

## What it does

1. **Parse** — Tree-sitter walks every `.go` file and extracts top-level declarations (functions, methods, types, consts, vars) as individual chunks, including leading doc comments.
2. **Embed** — each chunk's text (path + symbol + comments + source) is sent to a local Ollama embedding model to produce a dense vector.
3. **Store** — vectors are upserted into a Qdrant collection, keyed by a deterministic point ID so re-indexing is idempotent.
4. **Search** — a query string is embedded the same way, then Qdrant cosine-similarity search returns the closest chunks.

## Tech stack

| Component | Role |
|-----------|------|
| **Go 1.25** | language |
| **Cobra** | CLI framework (subcommands, flag parsing) |
| **Viper** | configuration (env vars, .env file, flags) |
| **Tree-sitter** (`go-tree-sitter` + `tree-sitter-go`) | AST-based Go chunking |
| **Ollama** | local embedding model server (default model: `embeddinggemma`) |
| **Ollama chat client** | local chat model server for file-summary generation (default model: `qwen3-coder:30b`) |
| **Qdrant** (gRPC) | vector database |
| **MCP Go SDK** | stdio MCP server transport |

## Single binary — three subcommands

### `lcs index` — index a repo

```bash
lcs index [flags] <repository-path>
```

Discovers all `.go` files under the git root, chunks them, embeds in batches, and upserts into Qdrant. Also generates LLM-based file summaries via Ollama and stores them as `file_summary` points alongside the `source_symbol` chunks.

```
--ollama-url       http://127.0.0.1:11434
--embedding-model  embeddinggemma
--qdrant-host      127.0.0.1
--qdrant-port      6334
--collection       local_code_chunks
--batch-size       16
--max-file-size    2097152   # 2 MiB
--skip-dir         <name>    # repeatable
--verbose
```

### `lcs search` — query from the CLI

```bash
lcs search [flags] <repository-path> <query>
```

Embeds the query, runs a similarity search, and prints ranked results with file:line and source.

```
--limit        8          # max results (1–100)
--path-prefix  ""         # filter by file path prefix
--symbol-type  ""         # function | method | type | const | var
--min-score    0.0
--json                    # output as JSON
```

### `lcs mcp` — MCP stdio server for AI agents

Exposes three tools over the Model Context Protocol stdio transport:

| Tool | Purpose |
|------|---------|
| `semantic_search` | natural-language search over an indexed repo |
| `index_repository` | index or refresh a repo on demand |
| `repository_status` | check whether a repo is indexed and how many points it has |

Configure in Claude Code (or any MCP host) by pointing to `lcs mcp`.

## Configuration

Priority order (highest first): CLI flag → `.env` file → environment variable → default.

`.env` file is searched in: `--config` path → `~/.config/local-code-search/.env` → directory of the binary.

| Variable | Default |
|----------|---------|
| `LOCAL_CODE_OLLAMA_URL` | `http://127.0.0.1:11434` |
| `LOCAL_CODE_EMBED_MODEL` | `embeddinggemma` |
| `LOCAL_CODE_QDRANT_HOST` | `127.0.0.1` |
| `LOCAL_CODE_QDRANT_GRPC_PORT` | `6334` |
| `LOCAL_CODE_QDRANT_COLLECTION` | `local_code_chunks` |
| `LOCAL_CODE_BATCH_SIZE` | `16` |
| `LOCAL_CODE_MAX_FILE_SIZE` | `2097152` |

## Quick start

```bash
# 1. Start dependencies
ollama serve                          # pull your embedding model first
podman run -p 6334:6334 qdrant/qdrant

# 2. Build
go build ./cmd/lcs

# 3. Index a repo
./lcs index /path/to/my-go-repo

# 4. Search
./lcs search /path/to/my-go-repo "HTTP middleware that validates JWT tokens"
```
