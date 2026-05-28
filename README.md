# Go Semantic Cache

A semantic caching layer for LLM queries in Go. Instead of calling the LLM for every request, it checks whether a semantically similar question has already been answered and returns the cached response instantly.

## Overview

Traditional caches match on exact strings. This cache uses **vector embeddings** to find semantically similar prompts — so "What is the capital of Japan?" and "Can you tell me Japan's capital city?" return the same cached answer.

**Built with:**
- [Ollama](https://ollama.com) — local LLM (`llama3.2`) and embeddings (`nomic-embed-text`)
- [Redis](https://redis.io) + [RediSearch](https://redis.io/docs/stack/search/) — vector storage and KNN similarity search
- [LangChainGo](https://github.com/tmc/langchaingo) — Go bindings for LLM and embedding clients

## How It Works

```
┌──────────────┐
│  User Input  │
└──────┬───────┘
       │
       ▼
┌──────────────────────────┐
│  Generate Embedding      │
│  (nomic-embed-text, 768d)│
└──────┬───────────────────┘
       │
       ▼
┌──────────────────────────┐
│  Redis FT.SEARCH         │
│  KNN-1 Cosine Similarity │
└──────┬───────────────────┘
       │
       ├── score ≤ threshold ──▶ CACHE HIT  ──▶ Return cached response
       │
       └── score > threshold ──▶ CACHE MISS
                                    │
                                    ▼
                            ┌───────────────┐
                            │  Call LLM     │
                            │  (llama3.2)   │
                            └───────┬───────┘
                                    │
                                    ▼
                            ┌───────────────────┐
                            │  Store in Redis   │
                            │  embedding + resp │
                            └───────┬───────────┘
                                    │
                                    ▼
                            Return LLM response
```

1. The user's prompt is converted into a 768-dimensional vector using `nomic-embed-text`
2. Redis performs a KNN-1 search against all cached vectors using cosine distance
3. If the closest match has a distance ≤ the threshold → **cache hit**, return the stored response
4. Otherwise → **cache miss**, call `llama3.2` to generate a response, then store both the embedding and response in Redis for future lookups

## Prerequisites

- **Go** 1.21+
- **Redis** with the [RediSearch](https://redis.io/docs/stack/search/) module
  ```bash
  # Easiest way — Redis Stack via Docker
  docker run -d --name redis-stack -p 6379:6379 redis/redis-stack-server:latest
  ```
- **Ollama** running locally
  ```bash
  # Pull the required models
  ollama pull llama3.2          # Text generation
  ollama pull nomic-embed-text  # Embeddings (768 dimensions)
  ```

## Quick Start

```bash
# Clone the repo
git clone https://github.com/duc2h/go-semantic-cache.git
cd go-semantic-cache

# Install dependencies
go mod tidy

# Build
go build -o go-semantic-cache .

# Run (make sure Redis and Ollama are running)
./go-semantic-cache
```

The app starts an interactive CLI. Type a question, get a response, and watch cache hits on repeated or similar questions:

```
Semantic Cache CLI (type 'exit' to quit)

You: What is the capital of France?
MISS [CACHE MISS] Generating via LLM...
AI: The capital of France is Paris.

You: Tell me the capital city of France
🎯 [CACHE HIT] Score: 0.062341
AI: The capital of France is Paris.
```

## How Redis Vector Search Works

The cache uses RediSearch's vector similarity search (VSS) capabilities:

**Index Setup**
- Each cached prompt is stored as a Redis Hash (`cache:<prompt>`) with two fields:
  - `prompt_vector` — the 768-dimensional float32 embedding, serialized as little-endian bytes
  - `response` — the LLM's text response
- A RediSearch index (`cache_index`) is created with an HNSW vector field configured for cosine distance

**Search (KNN-1)**
- On each query, the prompt is embedded and a `FT.SEARCH` command runs a KNN-1 query
- HNSW (Hierarchical Navigable Small World) provides approximate nearest-neighbor search in logarithmic time
- Cosine distance measures the angle between vectors: `0` = identical, `2` = opposite
- If the nearest neighbor's distance is within the threshold, it's a cache hit

## Code Structure

Single-file architecture (`main.go`):

| Component | Description |
|-----------|-------------|
| `SemanticCache` | Core struct wrapping Redis client, Ollama embedder, and Ollama LLM |
| `NewSemanticCache()` | Constructor — connects to Redis (RESP2 protocol), initializes Ollama clients |
| `SetupIndex()` | Creates the `cache_index` RediSearch index (HNSW, FLOAT32, 768 dims, COSINE) |
| `Ask()` | Main logic — embed → search → hit/miss → optional LLM call → cache store |
| `float32ToBytes()` | Serializes float32 slices to little-endian bytes for Redis vector storage |
| `main()` | Interactive CLI loop reading user input via stdin |

## Configuration

| Parameter | Default | Description |
|-----------|---------|-------------|
| Redis URL | `redis://localhost:6379/0` | Redis connection string |
| Threshold | `0.05` | Max cosine distance for a cache hit. Lower = stricter matching. Adjust based on embedding model — `nomic-embed-text` may need `0.10–0.15` for looser semantic matching |
| LLM Model | `llama3.2` | Ollama model for text generation |
| Embedding Model | `nomic-embed-text` | Ollama model for embeddings (768 dims) |
