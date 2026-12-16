# Bridge Gateway — BifrostAI

[![Go](https://img.shields.io/badge/Go-1.26+-00ADD8?logo=go)](https://go.dev/)
[![BifrostAI](https://img.shields.io/badge/BifrostAI-v1.4.4-blue)](https://github.com/maximhq/bifrost)
[![Docker](https://img.shields.io/badge/Docker-Compose-blue)](https://www.docker.com/)
[![DDD](https://img.shields.io/badge/Architecture-DDD-orange)](https://en.wikipedia.org/wiki/Domain-driven_design)

Bridge Gateway is an OpenAI-compatible API gateway built on **BifrostAI**. It is
written in Go and speaks directly to the Bifrost SDK (no HTTP proxy hop),
routing requests to Ollama, OpenAI, Mistral, Google Gemini, Anthropic, Groq,
Azure, Vertex, OpenRouter, vLLM and any OpenAI-compatible gateway. A small
enrichment pipeline applies the project's system prompt and response settings
before each call.

## Key features

- **Native BifrostAI SDK** — `github.com/maximhq/bifrost/core` is embedded
  directly in the process.
- **Multi-provider abstraction** — one OpenAI-compatible surface for cloud and
  local providers, including private OpenAI-compatible gateways.
- **HTMX web UI** — chat, a unified provider and model catalog, projects,
  per-project configurations and API keys, monitoring, plus RAG settings and a
  RAG test bench; server-rendered fragments with no external JavaScript bundle.
- **Business enrichment** — system-prompt injection, default model selection,
  strict response formats and generation parameters.
- **Tool and function calling** — `tools`, `tool_choice` and
  `parallel_tool_calls` are forwarded to the provider, and the model's
  `tool_calls` are returned untouched (streamed or not) so an agent can execute
  them and resume the conversation. Tool definitions are per request and never
  persisted.
- **Multi-tenant projects** — every configuration belongs to a project; API
  keys are scoped to a project and authenticate `/v1/*` calls against that
  project's active configuration.
- **Local ONNX engines** — embeddings and chat run in-process through a pure-Go
  ONNX Runtime binding. Artifacts live under `models/onnx/` (gitignored) and are
  downloaded on first start unless `ONNX_AUTO_DOWNLOAD=0`.
- **Retrieval-augmented generation** — project-scoped ingestion of text, PDF
  (parsed into Markdown) and images (OCR through the project's vision model),
  an in-memory HNSW index rebuilt from the stored vectors with an exact-scan
  fallback, and cited answers grounded in the retrieved passages under
  `/v1/rag/*`. The Open-RAG pipeline is integrated: ten chunking strategies
  (fixed, sentence, Markdown, semantic, recursive, structural, parent-child,
  late, graph and agentic), hybrid BM25/RRF retrieval, MMR and lexical
  reranking, a `score_threshold`, asynchronous ingestion tasks with retry and
  an SSE stream, plus `207` batch uploads.
- **Tier routing and failover** — a local classifier picks `fast`, `balanced`
  or `frontier`; provider saturation moves the request up the ladder and cools
  the failing tier down.
- **In-process monitoring** — traffic, p50/p95/p99 latency, routes, recent
  errors and LLM calls at `/monitoring`, with a live SSE feed at
  `/monitoring/events` and a JSON snapshot at `/monitoring/metrics.json`.
- **SQLite persistence** — a single file, no external database or cache
  service. Legacy JSON stores from `data/` are imported automatically.

## Presentation

A self-contained deck presents the product and its architecture:

- [`docs/bridge-gateway-presentation.html`](docs/bridge-gateway-presentation.html) — opens in a browser, no build or network;
- [`docs/bridge-gateway-presentation.pptx`](docs/bridge-gateway-presentation.pptx) — native, editable PowerPoint export.

## Architecture

```mermaid
flowchart TD
    %% Dark fills + light strokes keep the diagram readable in light and dark mode.
    classDef delivery fill:#1e40af,stroke:#bfdbfe,stroke-width:2px,color:#fff
    classDef app fill:#047857,stroke:#a7f3d0,stroke-width:2px,color:#fff
    classDef core fill:#5b21b6,stroke:#ddd6fe,stroke-width:2px,color:#fff
    classDef infra fill:#b91c1c,stroke:#fecaca,stroke-width:2px,color:#fff
    classDef store fill:#374151,stroke:#d1d5db,stroke-width:2px,color:#fff
    classDef root fill:#0f766e,stroke:#99f6e4,stroke-width:2px,color:#fff

    subgraph Delivery["Delivery"]
        direction TB
        API(["handlers/ — OpenAI + RAG API"]):::delivery
        UI(["web/ — HTMX UI + RAG pages"]):::delivery
    end

    subgraph App["Application"]
        direction TB
        UC(["application/ — gateway use cases"]):::app
        RAG(["application/rag — ingest, query, settings"]):::app
    end

    subgraph Core["Domain"]
        direction TB
        D(["domain/ — entities, ports, rules"]):::core
        DR(["domain/rag — documents, chunks, ranking"]):::core
    end

    subgraph Adapters["Infrastructure"]
        direction TB
        I(["infrastructure/ — SQLite, Bifrost, ONNX, cache, metrics"]):::infra
        SQL[("SQLite: projects, configs, keys, RAG chunks")]:::store
    end

    Root{{"Composition root: app.go, app_server.go, wiring.go"}}:::root
    
    Root -. assembles .-> Core
    Root -. assembles .-> Delivery
    Root -. assembles .-> Adapters
    Root -. assembles .-> App

    style Delivery fill:none,stroke:#3b82f6,stroke-width:2px,color:#3b82f6
    style App fill:none,stroke:#059669,stroke-width:2px,stroke-dasharray:5 5,color:#059669
    style Core fill:none,stroke:#8b5cf6,stroke-width:2px,color:#8b5cf6
    style Adapters fill:none,stroke:#dc2626,stroke-width:2px,stroke-dasharray:5 5,color:#dc2626
```

Dependencies only point inward:

```
handlers/  web/  ──►  application/  ──►  domain/
infrastructure/  ──────────────────────►  domain/
app.go + wiring.go = composition root (the only place that assembles everything)
```

### Ports and adapters at runtime

The same layers seen as a call path: delivery calls a use case, the use case
talks only to a domain port, and the composition root decides which adapter
implements that port.

```mermaid
flowchart TD
    classDef driver fill:#374151,stroke:#d1d5db,stroke-width:2px,color:#fff
    classDef service fill:#047857,stroke:#a7f3d0,stroke-width:2px,color:#fff
    classDef port fill:#0f766e,stroke:#99f6e4,stroke-width:2px,color:#fff
    classDef adapter fill:#1e40af,stroke:#bfdbfe,stroke-width:2px,color:#fff
    classDef external fill:#c2410c,stroke:#fed7aa,stroke-width:2px,color:#fff

    Client((API client)):::driver
    Client --> Delivery(["handlers/ and web/ consumer ports"]):::driver

    subgraph Services["Application: use cases"]
        direction TB
        ChatCase(["chat and embedding use cases"]):::service
        Tenancy(["project, config, provider, catalog"]):::service
        RagCase(["rag: ingest, query, settings"]):::service
        AuthCase(["auth: API key verification"]):::service
    end

    subgraph Ports["Domain ports: interfaces, no I/O"]
        direction TB
        LlmPort(["LLMProvider and StreamingLLMProvider"]):::port
        EmbedPort(["EmbeddingProvider and Classifier"]):::port
        RepoPort(["project, config, key, provider repositories"]):::port
        RagPort(["DocumentRepository, ChunkRepository, SettingsRepository"]):::port
        MiscPort(["Cache, TextExtractor and ImageReader"]):::port
    end

    subgraph Adapters["Infrastructure: adapters"]
        direction TB
        Bifrost(["Bifrost provider adapter"]):::adapter
        Onnx(["ONNX embeddings and SmolLM2 chat"]):::adapter
        Local(["deterministic local embedder"]):::adapter
        Stores(["SQLite stores behind Adapter[T]"]):::adapter
        Decorators(["cache, failover, tier and embedding routers"]):::adapter
        Obs(["metrics, config loader, text and PDF extractors, image OCR"]):::adapter
    end

    subgraph Backends["Backends"]
        direction TB
        Remote(["Ollama, OpenAI, Mistral, Gemini, Anthropic, Groq"]):::external
        Sqlite[("SQLite file")]:::external
        Runtime(["ONNX Runtime, in process"]):::external
    end

    Delivery --> Services
    Services --> Ports
    Ports -.-> Adapters
    Adapters --> Backends

    style Services fill:none,stroke:#8b5cf6,stroke-width:2px,stroke-dasharray:5 5,color:#8b5cf6
    style Ports fill:none,stroke:#0891b2,stroke-width:2px,stroke-dasharray:5 5,color:#0891b2
    style Adapters fill:none,stroke:#3b82f6,stroke-width:2px,color:#3b82f6
    style Backends fill:none,stroke:#ea580c,stroke-width:2px,stroke-dasharray:5 5,color:#ea580c
```

### Layer rules

- **DIP** — `handlers/ports.go` and `web/ports.go` declare narrow interfaces on
  the consumer side. Concrete use cases are injected by the composition root.
- **ISP** — a port only exposes the methods its consumer uses. `LLMProvider`
  and `StreamingLLMProvider` are separate: streaming is a capability, not an
  obligation.
- **OCP** — repository caches, LLM response caches, the tier router and the
  embedding router wrap ports without modifying them. Enabling or replacing a
  piece is a wiring change.
- **SRP** — entities and rules in `domain/`, orchestration in `application/`,
  technology in `infrastructure/`, presentation in `handlers/` and `web/`, and
  assembly in the composition root.
- **LSP** — every adapter (SQLite, cache, router, Bifrost, ONNX) is
  substitutable for its port and exercised by contract tests.

## Use cases

![Bridge Gateway use cases: chat, retrieval-augmented generation and tool calling](docs/usecases.svg)

One gateway, three request shapes. The diagram is a standalone SVG at
[`docs/usecases.svg`](docs/usecases.svg).

| Use case | Entry point | What the gateway adds |
|---|---|---|
| **Chat** | `POST /v1/chat/completions` | Project authentication, the active configuration, system prompt and defaults, then a provider call — JSON or SSE. |
| **RAG** | `POST /v1/rag/documents`, `/v1/rag/query`, `/v1/rag/search`, `/v1/rag/tasks/*` | Extraction, chunking (10 strategies), embeddings, HNSW retrieval (hybrid, MMR or lexical reranking), optional async tasks with retry/SSE and an answer grounded in the project's corpus with citations. |
| **Tools** | `POST /v1/chat/completions` with `tools` | Definitions are forwarded untouched, the model's `tool_calls` come back to the caller, who executes them and replays the result in a second turn. |

## Project structure

```
.
├── app.go                  # composition root: stores, services, handlers
├── app_server.go           # HTTP mux, middleware, graceful shutdown
├── main.go                 # flags and the thin startup wrapper
├── wiring.go               # LLM decorators, provider seeding, helpers
├── config.yaml             # models, cache, routing, classifier
├── domain/
│   ├── chat/               # ChatRequest, tool calls, StreamOptions, EnrichmentService
│   ├── config/             # ChatConfig, validation, JSON Schema builder
│   ├── embedding/          # embedding request/response, choices
│   ├── errs/               # typed error taxonomy and stable codes
│   ├── llm/                # LLMProvider port, result, ProviderError
│   ├── monitoring/         # metrics snapshot types
│   ├── project/            # Project and APIKey entities
│   ├── provider/           # Provider and catalog model entities
│   ├── rag/                # documents, chunks, settings, chunking, ranking, prompt
│   ├── routing/            # tier rules, failure classification, cooldown keys
│   └── shared/             # cache, ID and repository contracts
├── application/
│   ├── auth/  catalog/  chat/  config/  embedding/
│   ├── entity/             # generic CRUD use case
│   ├── project/            # projects and API keys
│   ├── provider/
│   └── rag/                # ingestion, retrieval, grounded answers, settings
├── infrastructure/
│   ├── config/  metrics/   # configuration loading, metrics collection
│   ├── *_store.go          # SQLite repositories
│   ├── rag_*.go            # RAG stores, text/PDF-to-Markdown extractors, image OCR
│   ├── cached*.go          # repository and LLM caches
│   ├── bifrost*.go         # Bifrost adapters and conversions (multimodal included)
│   ├── routing*.go         # tier ladder and failover
│   ├── onnx*.go            # ONNX embeddings, chat and tokenizers
│   └── jsonimport.go       # legacy JSON → SQLite migration
├── handlers/               # OpenAI-compatible HTTP delivery
│   ├── chat/  embeddings/  models/  rag/  httpx/
├── web/                    # HTMX controllers per feature (incl. RAG pages)
│   ├── rag.go              # RAG settings page and project selection
│   ├── rag_test_page.go    # RAG upload, corpus, query/search handlers
│   ├── templates/  static/
├── docs/                   # embedded OpenAPI document and slide deck
├── tests/                  # end-to-end delivery tests
└── tools/caps/             # readability cap checker
```

## Getting started

### Requirements

- Go 1.26 or newer.
- Optional: Podman or Docker with Compose for the container workflow.
- Optional: a local Ollama instance for the default model.

### Build and run

```bash
# Build the binary
make build

# Run (port from BRIDGE_PORT in .env, otherwise 8080)
make run

# Or run directly, forcing a port
go run . --config config.yaml --port 4000
```

The startup order is: load `config.yaml`, download missing ONNX artifacts
(non-blocking), open and migrate SQLite, import legacy JSON, build the stores
and use cases, seed the local providers, then serve HTTP with graceful
shutdown.

### Web UI

The HTMX interface is available at `http://localhost:4000` when
`BRIDGE_PORT=4000` (the compose default), or `http://localhost:8080` when no
port is configured.

| Route | Method | Purpose |
|---|---|---|
| `/` | GET | Chat page |
| `/chat/send` | POST | Send a message, return HTMX bubbles |
| `/models` | GET | Redirect to `/providers` (legacy URL) |
| `/models` | POST | Add a catalog model |
| `/models/{id}` | DELETE | Remove a catalog model |
| `/providers` | GET/POST | Unified provider catalog with models, create a provider |
| `/providers/{id}/edit` | GET | Provider edit fragment |
| `/providers/{id}` | POST/DELETE | Update or delete a provider |
| `/projects` | GET/POST | List or create projects |
| `/projects/{pid}` | GET | Project detail: configurations and keys |
| `/projects/{pid}/configs` | POST | Create a configuration |
| `/projects/{pid}/configs/{cid}` | POST/DELETE | Update or delete a configuration |
| `/projects/{pid}/configs/{cid}/activate` | POST | Activate one configuration per project |
| `/projects/{pid}/configs/{cid}/duplicate` | POST | Duplicate a configuration |
| `/projects/{pid}/configs/{cid}/edit` | GET | Configuration edit fragment |
| `/projects/{pid}/keys` | POST | Create an API key (secret shown once) |
| `/projects/{pid}/keys/{kid}` | DELETE | Revoke an API key |
| `/configs` | GET | Redirect to `/projects` (legacy URL) |
| `/monitoring` | GET | Monitoring dashboard |
| `/monitoring/stats` | GET | HTMX dashboard fragment |
| `/monitoring/events` | GET | SSE stream of dashboard fragments (pub/sub) |
| `/monitoring/metrics.json` | GET | JSON metrics snapshot |
| `/monitoring/logs` | GET | LLM call log modal fragment (inputs and outputs) |
| `/monitoring/logs.json` | GET | LLM call log export (JSON download) |
| `/monitoring/logs.csv` | GET | LLM call log export (CSV download) |
| `/rag` | GET | RAG settings, index, corpus and query test bench |
| `/rag/settings` | GET/POST | Legacy page URL (redirects to `/rag`) and per-project parameters save |
| `/rag/upload` | POST | Index a document from the RAG page |
| `/rag/query` | POST | Answer or search-only HTMX fragment |
| `/rag/documents/{id}/chunks` | GET | Passages and text of one document (HTMX fragment) |
| `/rag/documents/{id}/delete` | POST | Delete a document from the RAG page |
| `/rag/index/rebuild` | POST | Rebuild the HNSW index |
| `/rag/test` | GET | Legacy page URL (redirects to `/rag`) |
| `/health/liveness` | GET | Liveness probe |
| `/health/readiness` | GET | Readiness probe |
| `/health/test_connection` | GET | Provider connectivity check |

The UI stays in French; code, comments and developer documentation are in
English.

## Testing and CI

```bash
make test        # fast integration suite: go test ./tests/ -v -count=1
make test-all    # every package: go test ./... -count=1
make test-race   # every package with the race detector
make vet         # go vet ./...
make caps        # file/function/nesting limits
make ci          # fmt + vet + race tests + build
```

The CI workflow (`.github/workflows/ci.yml`) runs formatting, `go vet`, the
readability caps, race tests and a full build on every push and pull request.

### Readability caps

Production Go files must obey:

- at most **300 lines** per file;
- at most **40 lines** per function;
- at most **3 nested control-flow levels**.

`tools/caps` enforces all three. Tests are excluded from the size caps.

## Docker Compose

The gateway is self-contained: SQLite for persistence and an in-memory cache.
`compose.yml` declares a single `gateway` service. The Dockerfile is
multi-stage: a glibc `golang` builder cross-compiles the binary, and a minimal
Debian runtime provides glibc and CA certificates.

> **Why Debian and not `scratch`?** The local ONNX engine loads its runtime with
> `purego`; the no-CGO path imports `libdl.so.2` and `libc.so.6`, so the binary
> is dynamically linked against glibc. SQLite itself uses the pure-Go
> `modernc.org/sqlite` driver, so `CGO_ENABLED=0` is still sufficient.

> **Why a glibc builder and not Alpine?** The Go linker records the ELF
> interpreter of the build host. An Alpine builder records the musl loader,
> which the Debian runtime does not have, and the container fails with
> `exec /bridge-gateway: no such file or directory`. The runtime stage also
> runs the binary once during the build so an interpreter or architecture
> mismatch fails the build instead of the deployment.

```bash
make docker-up      # build and start
make docker-logs    # follow logs
make docker-down    # stop
make docker-reset   # remove volumes and rebuild
```

`compose.yml` publishes `${BRIDGE_PORT:-4000}` on the host and listens on port
8080 inside the container (the existing service contract). It mounts
`config.yaml` read-only and `./data` for SQLite. `.env` is optional (`required: false`), so a clean clone starts without
secrets; set `BIFROST_MASTER_KEY` before exposing the service.

Container networking: `localhost` inside the container is the container
itself. To reach Ollama on the host, compose sets
`OLLAMA_HOST=http://host.docker.internal:11434` and adds the
`host.docker.internal:host-gateway` mapping.

## Render deployment

`render.yaml` describes a single Docker Web Service. It is optional: Render can
auto-detect the `Dockerfile`. The manifest sets `BRIDGE_PORT=4000`,
`ONNX_AUTO_DOWNLOAD=1`, and leaves `BIFROST_MASTER_KEY` as a secret to enter in
the Render UI. Update `OLLAMA_HOST` for the network where Ollama runs.

| Data | Where | How |
|---|---|---|
| SQLite database | `/tmp/bridge-gateway.db` or a persistent disk | `BRIDGE_DB` or `--db` |
| Master key | Render environment | `BIFROST_MASTER_KEY` (never committed) |
| Model settings | `config.yaml` baked into the image | `COPY config.yaml /config.yaml` |
| ONNX artifacts | Downloaded at first start | `ONNX_AUTO_DOWNLOAD=1`, or pre-provision `models/onnx/` |
| Ollama endpoint | Render environment or host DNS | `OLLAMA_HOST` |

`BRIDGE_PORT` controls both the Render service port and the default listen
port. An explicit `--port` flag wins over the environment.

## Persistence and cache

**SQLite.** All persistence goes through one file (`data/bridge.db` by default,
override with `--db`). Every table uses `(id TEXT PRIMARY KEY, payload TEXT NOT
NULL)` with JSON payloads and JSON indexes on filtered fields:

| Table | Contents |
|---|---|
| `projects` | Projects |
| `chat_configs` | Chat configurations |
| `api_keys` | API key metadata and SHA-256 digest |
| `providers` | Provider endpoints |
| `catalog_models` | Registered models |
| `rag_settings` | Per-project RAG parameters (embedding model, top_k, chunking, prompt) |
| `rag_documents` | Indexed RAG documents |
| `rag_chunks` | Embedded passages and vectors |
| `rag_tasks` | Asynchronous ingestion tasks |

```mermaid
erDiagram
    PROJECTS ||--o{ CHAT_CONFIGS : owns
    PROJECTS ||--o{ API_KEYS : owns
    PROJECTS ||--o{ RAG_DOCUMENTS : owns
    PROJECTS ||--|| RAG_SETTINGS : configures
    RAG_DOCUMENTS ||--o{ RAG_CHUNKS : contains
    PROVIDERS ||--o{ CATALOG_MODELS : serves
```

The schema is created at startup and legacy JSON files from `data/` are
imported idempotently: imported files are renamed to `.imported`, existing IDs
are never overwritten, and re-running the import does not duplicate records.

**In-memory cache.** Repository reads use a short TTL (15 s by default) so UI
edits become visible quickly. LLM responses use a separate cache (5 min by
default). Both are bounded and swept in-process; disabling either is a
configuration change.

**API keys.** Only the SHA-256 hash of a key is stored. The plaintext secret is
shown once when the key is created.

## Tier routing and failover

Each project configuration carries an optional tier:

```
fast < balanced < frontier
```

When routing is enabled, a small local model classifies the conversation
(`fast` for short factual tasks, `balanced` for multi-step reasoning and code,
`frontier` for ambiguous design work or long contexts). The verdict is applied
only above `min_confidence`; otherwise the active configuration is kept.

On a provider failure, the request moves up one tier and the failed tier is
cooled down for `cooldown`. Failure reasons are classified in
`domain/routing`: rate limits, quota exhaustion, context overflow, transient
outages and rejected credentials are retryable; validation errors and
cancellation are not. Routing is disabled by default in `config.yaml`.

## Monitoring

`/monitoring` renders an HTMX dashboard with traffic, latency percentiles,
route counts, recent errors, Go runtime statistics and LLM calls.
`/monitoring/metrics.json` returns the same snapshot for scraping or uptime
checks. Metrics are collected in-process; no agent is required.

`/monitoring/events` is a Server-Sent Events stream: the collector publishes a
snapshot after each recorded request or LLM call, throttled to two frames per
second and coalesced per subscriber so a slow client resumes on the newest
state. The page replaces its dashboard fragment on every `dashboard` event, a
keep-alive comment every 15 s holds the connection through proxies, and a 3 s
refresh keeps the timeline moving on an idle gateway. `EventSource` reconnects
automatically, and the handler clears the server write deadline for the
connection only.

The **Logs** button opens a modal with the last 100 LLM calls: the messages sent
to the provider, the answer it produced, the model that actually served it, the
latency and any error. The list filters by provider, model, status (`ok` /
error) and date range (`from` / `to`, inclusive whole days in local time); the
JSON (`/monitoring/logs.json`) and CSV (`/monitoring/logs.csv`) exports accept
the same query parameters, so a download contains exactly what the modal shows.
Entries are kept in
memory only, bounded, and each text field is truncated at 4000 characters; a
cache hit is not a provider call, so it does not appear in the journal.

## Local ONNX models

### Embeddings

The default embedding model is `onnx/all-MiniLM-L6-v2`. Other local models are
discovered under `models/onnx/` (a directory containing `model.onnx` and
`vocab.txt`). Requests are routed by the model name:

- `onnx/...` → local ONNX embedder;
- `local/...` → deterministic local embedder (no model files needed);
- anything else → the configured Bifrost provider.

Missing artifacts are downloaded on first start. `ONNX_AUTO_DOWNLOAD=0`
disables all downloads for offline deployments, and `ONNX_RUNTIME_LIB` points
to a non-default ONNX Runtime shared library.

### Chat

The local chat engine uses the SmolLM2 ONNX export under
`models/onnx/chat/smollm2-135m-instruct/` (`model.onnx`, `config.json`,
`generation_config.json`, `tokenizer.json`, `tokenizer_config.json`). It
supports greedy and temperature/top-p sampling, streaming and end-of-sequence
detection. A missing artifact produces an explicit error naming the file.

## API examples

### Chat completion

```bash
curl -X POST 'http://localhost:4000/v1/chat/completions' \
  -H 'Authorization: Bearer sk-bridge-XXXX' \
  -H 'Content-Type: application/json' \
  -d '{
    "model": "gemma4:e4b",
    "messages": [{"role": "user", "content": "Explain goroutines in one paragraph."}]
  }'
```

### Streaming

```bash
curl -N -X POST 'http://localhost:4000/v1/chat/completions' \
  -H 'Authorization: Bearer sk-bridge-XXXX' \
  -H 'Content-Type: application/json' \
  -d '{
    "model": "gemma4:e4b",
    "messages": [{"role": "user", "content": "Count from 1 to 5."}],
    "stream": true,
    "stream_options": {"include_usage": true}
  }'
```

The stream is server-sent events. The final usage frame is separate from the
content frames, matching the OpenAI contract.

### Tool calling

The gateway forwards tool definitions and returns the calls the model asks for;
it never executes a tool itself. The client runs the call and sends the result
back, so the loop stays under the caller's control.

| Request field | Accepted shape |
|---|---|
| `tools` | `[{"type":"function","function":{"name","description","parameters","strict"}}]`; `parameters` is a JSON Schema passed through unrewritten |
| `tool_choice` | `"auto"`, `"none"`, `"required"`, or `{"type":"function","function":{"name":"..."}}` |
| `parallel_tool_calls` | boolean |

Messages accept `tool_calls` on an `assistant` turn and `tool_call_id` (plus an
optional `name`) on a `tool` turn, so a complete agent transcript can be
replayed as-is.

First turn — the model asks for a tool:

```bash
curl -X POST 'http://localhost:4000/v1/chat/completions' \
  -H 'Authorization: Bearer sk-bridge-XXXX' \
  -H 'Content-Type: application/json' \
  -d '{
    "model": "gemma4:e4b",
    "messages": [{"role": "user", "content": "Read the file a."}],
    "tools": [{
      "type": "function",
      "function": {
        "name": "read_file",
        "description": "Read a file from the workspace",
        "parameters": {
          "type": "object",
          "properties": {"path": {"type": "string"}},
          "required": ["path"]
        }
      }
    }],
    "tool_choice": "auto"
  }'
```

```json
{
  "choices": [{
    "index": 0,
    "message": {
      "role": "assistant",
      "content": "",
      "tool_calls": [{
        "id": "call_1",
        "type": "function",
        "function": {"name": "read_file", "arguments": "{\"path\":\"a\"}"}
      }]
    },
    "finish_reason": "tool_calls"
  }]
}
```

The arguments are the JSON the model produced; the bridge does not parse or
rewrite them. An assistant turn that only calls tools keeps an empty `content`,
which is what providers expect.

Second turn — the tool result goes back into the same conversation, with the
assistant call that produced it and the original tool definitions:

```json
{
  "model": "gemma4:e4b",
  "messages": [
    {"role": "user", "content": "Read the file a."},
    {"role": "assistant", "content": "", "tool_calls": [{
      "id": "call_1", "type": "function",
      "function": {"name": "read_file", "arguments": "{\"path\":\"a\"}"}
    }]},
    {"role": "tool", "tool_call_id": "call_1", "content": "content of a"}
  ],
  "tools": [{"type": "function", "function": {"name": "read_file", "parameters": {"type": "object"}}}]
}
```

With `"stream": true`, calls arrive as OpenAI deltas: the name in the first
fragment, then the arguments by pieces, each tagged with its `index` so a
client can rebuild parallel calls. A final frame carries
`"finish_reason":"tool_calls"`, and `[DONE]` closes the stream.

Behaviour to keep in mind:

- tool definitions belong to the request, not to the stored project
  configuration: they are not persisted and do not appear in the UI;
- a request that carries tools bypasses the LLM response cache, since the
  decision depends on state the client just observed;
- the history window keeps the last 40 messages and drops leading `tool`
  messages, because a result without its assistant call is rejected by
  providers;
- `finish_reason` is the provider's own value when it announces one, otherwise
  `tool_calls` when calls are present and `stop` when none are;
- the master-key path stays a dry-run enrichment echo and does not call a
  provider, so tools work through a project API key.

### Embeddings

```bash
curl -X POST http://localhost:4000/v1/embeddings \
  -H 'Authorization: Bearer sk-bridge-XXXX' \
  -H 'Content-Type: application/json' \
  -d '{"model":"onnx/all-MiniLM-L6-v2","input":"The cat sleeps on the sofa."}'
```

### Retrieval-augmented generation

Upload a document to the project's corpus (synchronous):

```bash
curl -X POST http://localhost:4000/v1/rag/documents \
  -H 'Authorization: Bearer sk-bridge-XXXX' \
  -F 'file=@notes.txt'

# A PDF is parsed into Markdown, an image is transcribed by the active model
curl -X POST http://localhost:4000/v1/rag/documents \
  -H 'Authorization: Bearer sk-bridge-XXXX' \
  -F 'file=@rapport-2026.pdf'
```

Ask a question; the answer is grounded in the retrieved passages and cites them:

```bash
curl -X POST http://localhost:4000/v1/rag/query \
  -H 'Authorization: Bearer sk-bridge-XXXX' \
  -H 'Content-Type: application/json' \
  -d '{"question":"What is the alpha project called?","top_k":4}'
```

`GET /v1/rag/documents` lists the corpus, `DELETE /v1/rag/documents/{id}`
removes a document, and `POST /v1/rag/search` returns passages without calling
the model; it accepts an optional `score_threshold` to drop low-scoring
passages. Async uploads return `202` and a task to follow on
`GET /v1/rag/tasks/{id}`, `POST /v1/rag/tasks/{id}/retry` (resumes from the
failed stage) and the SSE stream `GET /v1/rag/tasks/stream`. Repeat the `files`
field to send a batch; the answer is `207` with one result per file, so one
refused file does not fail the others.

```bash
# Asynchronous ingestion, then poll the task
curl -X POST 'http://localhost:4000/v1/rag/documents?async=true' \
  -H 'Authorization: Bearer sk-bridge-XXXX' -F 'file=@notes.txt'
curl http://localhost:4000/v1/rag/tasks/<task_id> \
  -H 'Authorization: Bearer sk-bridge-XXXX'

# Batch (207)
curl -X POST http://localhost:4000/v1/rag/documents \
  -H 'Authorization: Bearer sk-bridge-XXXX' -F 'files=@a.pdf' -F 'files=@b.md'
```

The same workflow is available in the web UI under **RAG Test**;
embedding model, `top_k`, chunking and extra instructions are configured per
project under **RAG Paramètres**. Every `/v1/rag/*` call requires a project API
key: the project is derived from that token, and the master key is rejected.

Supported uploads are text, Markdown, CSV, JSON, log, YAML, XML, HTML, PDF and
images (PNG, JPEG, WebP, GIF, BMP, TIFF), 25 MiB maximum. Office files are
rejected explicitly.

- **PDF** — the text layer of every page is parsed into **Markdown**: headings
are detected by font size (or a short bold line), list items by their bullet or
number (nesting follows the indent), paragraphs are re-glued across line breaks
and hyphenated words are reattached. The chunker and the model therefore work
on structured text instead of one flat run of words. The parser is pure Go
(`github.com/ledongthuc/pdf`): no Poppler, Java or other system dependency is
added to the image. A scanned PDF has no text layer, so it is rejected with
"document has no readable text" unless it was OCR'd beforehand.
- **Images** — transcribed by the text model of the project's **active
configuration**, which must accept image parts (for example `gpt-4o`,
`mistral-small-latest`, `llava`, `qwen2-vl`). The transcription keeps the
visible text in reading order and falls back to a short factual description
when the image carries none, so a picture stays searchable. Without an active
configuration the upload fails with an explicit message.

The chunking method and target size are chosen per project on the RAG settings
page. `fixed` slides a window of `chunk_size` characters with `chunk_overlap`,
snapping back to the nearest paragraph or line boundary. `sentence` keeps
sentences and paragraphs whole and groups them up to the target. `markdown`
splits on Markdown headings (fenced code aside) and prefixes every passage with
its heading. `semantic` embeds each sentence and groups neighbours whose
vectors are close, at the cost of one extra embedding batch per upload.
`recursive` splits on the coarsest separator that fits (paragraph, line,
sentence, word, character). `structural` tracks the Markdown/HTML heading
hierarchy and prefixes each passage with the full path (`Guide › Install`).
`parent_child` indexes small child passages while keeping the parent text for
the prompt. `late` blends the whole-document vector into each passage vector
(weight 0.3). `graph` attaches the RDF facts each passage states (entities,
types, descriptions and relations, serialized as N-Triples) and includes them
in the prompt. `agentic` asks the project's active chat model to split the
document into coherent passages, one request per 6000-character window.

Retrieval is the second configurable stage. `dense` ranks passages with the
HNSW graph (or the exact cosine scan). `hybrid` also scores the same passages
with BM25 over their text and merges both rankings through Reciprocal Rank
Fusion, so an acronym, a part number or a quoted reference is not lost between
semantically close passages. An optional `mmr` reranker then reorders the
candidate pool to remove redundancy: `mmr_lambda` weights relevance against
diversity (0.1 to 1, default 0.7), and `retrieval_candidates` sizes the pool
fetched before that stage (at least `top_k`). `lexical` replaces each score
with a blend of the retrieval score and a lexical overlap score (term
coverage, term frequency, exact phrase and file-name match). Every stage is
stored per project and shown on the settings page as the active chain.

Retrieval uses a per-project, in-memory HNSW graph built from the stored
vectors. The graph is rebuilt from SQLite after a restart, updated by
ingestions, and keeps deletions as tombstones until a compaction rebuild. Any
cold, over-capacity or failed state falls back to the exact cosine scan and
sets `degraded: true` in the response. The parameters (`hnsw_m`,
`hnsw_ef_construction`, `hnsw_ef_search`, tombstone ratio and memory cap) live
on the RAG settings page; `GET /v1/rag/index/status` and
`POST /v1/rag/index/rebuild` expose the same status to scripts. The design and
open decisions are documented in `hnsw-spec.md`.

The request and response shapes are in
`docs/openapi.yaml`, also served at `/openapi.yaml`.

### Models and errors

```bash
curl http://localhost:4000/v1/models -H 'Authorization: Bearer sk-bridge-XXXX'
```

```json
{"object":"list","data":[{"id":"gemma4:e4b","object":"model","created":1791195330,"owned_by":"ollama"}]}
```

Errors use the OpenAI shape with a stable code:

```json
{"error":{"code":"invalid_api_key","message":"invalid or missing API key","param":null,"type":"authentication_error"}}
```

### OpenAPI

The embedded spec is served at `/openapi.yaml`, and a documentation page is
available at `/docs`.

## Structured output

`response_format` supports:

- `text` — plain text;
- `json_object` — JSON mode without a schema;
- `json_schema` — strict schema, sent as `response_format.json_schema`.

The UI's schema builder produces `additionalProperties: false` and a sorted
`required` list. Strict mode is only advertised when every property is
required, which is what OpenAI enforces.

```json
{
  "model": "gemma4:e4b",
  "messages": [{"role": "user", "content": "Return a person."}],
  "response_format": {
    "type": "json_schema",
    "json_schema": {
      "name": "person",
      "strict": true,
      "schema": {
        "type": "object",
        "properties": {"name": {"type": "string"}},
        "required": ["name"],
        "additionalProperties": false
      }
    }
  }
}
```

## Provider configuration

Providers are stored in SQLite and can be managed from `/providers`. A provider
has a name, a default base URL and an optional default API key. API keys may be
environment placeholders:

- `{env:VAR}`
- `env:VAR`
- `${VAR}`
- `$VAR`

Configuration forms autofill the provider's URL and key, and the API key can be
overridden per configuration. OpenAI-compatible private gateways and vLLM use
the OpenAI protocol with a custom base URL.

## Configuration reference

`config.yaml` contains:

- `model_list` — gateway models exposed by `/v1/models`;
- `general_settings.master_key` — master key, usually
  `os.environ/BIFROST_MASTER_KEY`;
- `cache.stores` and `cache.llm_responses` — TTL, max entries, enable flags;
- `routing` — enable flag, classifier model, confidence threshold, cooldown,
  attempts and Bifrost retries.

Environment variables:

| Variable | Default | Purpose |
|---|---|---|
| `BRIDGE_PORT` | `8080` (flag), `.env` overrides | Listen port; compose publishes it on the host |
| `BRIDGE_DB` | `data/bridge.db` | SQLite file path (or use `--db`) |
| `BIFROST_MASTER_KEY` | empty | Master key for API authentication |
| `ONNX_AUTO_DOWNLOAD` | `1` | Download missing ONNX artifacts on first start |
| `ONNX_RUNTIME_LIB` | platform default | ONNX Runtime shared library path |
| `OLLAMA_HOST` | `http://localhost:11434` | Ollama endpoint for local providers |

CLI flags: `--config`, `--port`, `--db`, `--import-json`.

## Troubleshooting

- **`invalid_api_key`** — create a key in the project UI and send it as
  `Authorization: Bearer ...`.
- **`onnx runtime not configured`** — install the ONNX Runtime shared library
  or set `ONNX_RUNTIME_LIB`; for a fully offline deployment also set
  `ONNX_AUTO_DOWNLOAD=0` and pre-provision `models/onnx/`.
- **Ollama unreachable from a container** — use
  `http://host.docker.internal:11434` (compose sets this automatically) instead
  of `localhost`.
- **Routing feels slow** — the classifier is called on every uncached request;
  use a small, fast local model in `routing.classifier.model`.
- **A tier keeps failing** — inspect `/monitoring` and the logs; the failing
  tier is cooled down for `routing.cooldown` before it is retried.
- **Image upload fails with "image OCR needs an active configuration with a
  vision model"** — activate a configuration whose model accepts image parts
  for that project, then retry; the transcription reuses the same credential
  and endpoint as chat.
- **PDF rejected with "document has no readable text"** — the file is a scan
  without a text layer; run OCR on it first and upload the resulting text.
