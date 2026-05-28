# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Project Overview

A Go semantic cache that intercepts LLM queries and returns cached responses when a semantically similar prompt has been asked before. Uses Redis with RediSearch vector indexing (HNSW, cosine distance) for similarity lookup, and Ollama embeddings (`nomic-embed-text`, 768 dimensions) via LangChainGo for vectorization. Text generation uses `llama3.2` via Ollama.

## Build & Run

```bash
# Build
go build -o go-semantic-cache .

# Run (requires Redis with RediSearch module and Ollama running)
./go-semantic-cache

# Run directly
go run main.go
```

The app runs an interactive CLI loop, reading user prompts from stdin. Type `exit` or Ctrl+D to quit.

## Prerequisites

- **Redis** with the [RediSearch](https://redis.io/docs/stack/search/) module running on `localhost:6379`
- **Ollama** running on `localhost:11434` with models pulled:
  - `ollama pull llama3.2` (text generation)
  - `ollama pull nomic-embed-text` (embeddings)

## Architecture

Single-file (`main.go`) with one core type:

- **`SemanticCache`** — wraps a Redis client, a LangChainGo Ollama embedder (`nomic-embed-text`), and an Ollama LLM (`llama3.2`). The `Ask` method: (1) embeds the prompt, (2) runs `FT.SEARCH` KNN-1 against the `cache_index`, (3) returns the cached response if cosine distance ≤ threshold, otherwise calls the LLM and stores the result as a Redis hash (`cache:<prompt>`) with the embedding vector and response text.
- **`NewSemanticCache`** — constructor that connects to Redis with RESP2 protocol (`opt.Protocol = 2`, required for RediSearch FT.SEARCH response parsing) and initializes two separate Ollama clients (one for LLM, one for embeddings).
- **`SetupIndex`** — creates the `cache_index` RediSearch index (HNSW, FLOAT32, 768 dims, COSINE) if it doesn't already exist.
- **`float32ToBytes`** — little-endian serialization of float32 slices for Redis vector storage.

The similarity threshold (cosine distance) is set to `0.05` in `main()` — lower values require closer semantic matches. For `nomic-embed-text`, a threshold of `0.10–0.15` may be needed for looser semantic matching.
