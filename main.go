package main

import (
	"bufio"
	"context"
	"fmt"
	"log"
	"math"
	"os"
	"strings"

	"github.com/redis/go-redis/v9"
	"github.com/tmc/langchaingo/embeddings"
	"github.com/tmc/langchaingo/llms"
	"github.com/tmc/langchaingo/llms/ollama"
)

type SemanticCache struct {
	redisClient *redis.Client
	embedder    *embeddings.EmbedderImpl
	llm         *ollama.LLM
	threshold   float32
}

func NewSemanticCache(redisURL string, threshold float32) (*SemanticCache, error) {
	opt, err := redis.ParseURL(redisURL)
	if err != nil {
		return nil, err
	}
	opt.Protocol = 2
	rdb := redis.NewClient(opt)

	llm, err := ollama.New(
		ollama.WithModel("llama3.2"),
	)
	if err != nil {
		return nil, err
	}

	embeddingLLM, err := ollama.New(
		ollama.WithModel("nomic-embed-text"),
	)
	if err != nil {
		return nil, err
	}

	embedder, err := embeddings.NewEmbedder(embeddingLLM)
	if err != nil {
		return nil, err
	}

	return &SemanticCache{
		redisClient: rdb,
		embedder:    embedder,
		llm:         llm,
		threshold:   threshold,
	}, nil
}

// SetupIndex creates the Redis vector index if it doesn't exist.
func (sc *SemanticCache) SetupIndex(ctx context.Context) error {
	err := sc.redisClient.Do(ctx, "FT.CREATE", "cache_index", "ON", "HASH", "PREFIX", "1", "cache:", "SCHEMA", "prompt_vector", "VECTOR", "HNSW", "6", "TYPE", "FLOAT32", "DIM", "768", "DISTANCE_METRIC", "COSINE", "response", "TEXT").Err()
	if err != nil && err.Error() != "Index already exists" {
		return err
	}
	return nil
}

// float32ToBytes converts a float32 slice to a byte slice for Redis
func float32ToBytes(floats []float32) []byte {
	bytes := make([]byte, 0, len(floats)*4)
	for _, f := range floats {
		b := math.Float32bits(f)
		bytes = append(bytes, byte(b), byte(b>>8), byte(b>>16), byte(b>>24))
	}
	return bytes
}

// Ask queries the cache first, and if there's a miss, queries the LLM
func (sc *SemanticCache) Ask(ctx context.Context, prompt string) (string, error) {
	vector, err := sc.embedder.EmbedQuery(ctx, prompt)
	if err != nil {
		return "", fmt.Errorf("failed to embed query: %w", err)
	}

	vectorBytes := float32ToBytes(vector)

	searchQuery := "*=>[KNN 1 @prompt_vector $vec AS score]"
	res, err := sc.redisClient.Do(ctx, "FT.SEARCH", "cache_index", searchQuery, "PARAMS", "2", "vec", vectorBytes, "DIALECT", "2", "RETURN", "2", "score", "response").Result()

	if err == nil {
		results := res.([]interface{})
		numResults := results[0].(int64)

		fmt.Printf("Number of cache results: %d\n", numResults)

		if numResults > 0 {
			fields := results[2].([]interface{})
			var score float64
			var cachedResponse string

			for i := 0; i < len(fields); i += 2 {
				key := fields[i].(string)
				if key == "score" {
					fmt.Sscanf(fields[i+1].(string), "%f", &score)
				} else if key == "response" {
					cachedResponse = fields[i+1].(string)
				}
			}

			// fmt.Printf("[Score] %f\n, cachedResponse %s \n", score, cachedResponse)
			if float32(score) <= sc.threshold {
				fmt.Printf("🎯 [CACHE HIT] Score: %f\n", score)
				return cachedResponse, nil
			}
		}
	} else {
		log.Printf("Warning: cache search failed: %v", err)
	}

	fmt.Println("MISS [CACHE MISS] Generating via LLM...")

	llmResponse, err := llms.GenerateFromSinglePrompt(ctx, sc.llm, prompt)
	if err != nil {
		return "", fmt.Errorf("llm call failed: %w", err)
	}

	cacheKey := fmt.Sprintf("cache:%s", prompt)
	err = sc.redisClient.HSet(ctx, cacheKey, map[string]interface{}{
		"prompt_vector": vectorBytes,
		"response":      llmResponse,
	}).Err()
	if err != nil {
		log.Printf("Warning: failed to write to cache: %v", err)
	}

	return llmResponse, nil
}

func main() {
	ctx := context.Background()

	cache, err := NewSemanticCache("redis://localhost:6379/0", 0.05)
	if err != nil {
		log.Fatalf("Failed to init cache: %v", err)
	}

	if err := cache.SetupIndex(ctx); err != nil {
		log.Fatalf("Failed to setup index: %v", err)
	}

	fmt.Println("Semantic Cache CLI (type 'exit' to quit)")
	scanner := bufio.NewScanner(os.Stdin)
	for {
		fmt.Print("\nYou: ")
		if !scanner.Scan() {
			break
		}
		input := strings.TrimSpace(scanner.Text())
		if input == "" {
			continue
		}
		if input == "exit" {
			break
		}

		ans, err := cache.Ask(ctx, input)
		if err != nil {
			log.Printf("Ask failed: %v", err)
			continue
		}
		fmt.Printf("AI: %s\n", ans)
	}
}
