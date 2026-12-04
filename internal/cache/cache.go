// Package cache is a semantic response cache stored in Redis.
//
// A cached answer is reused only when the model and every earlier message
// match exactly (the "context"), and the last user message is similar
// enough to a cached one (cosine similarity >= threshold).
package cache

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/ankit-sahoo-10/LLM-Gateway/internal/provider"
	"github.com/redis/go-redis/v9"
)

type Cache struct {
	rdb        redis.UniversalClient
	embedder   Embedder
	threshold  float64
	ttl        time.Duration
	maxEntries int64
}

func New(rdb redis.UniversalClient, embedder Embedder, threshold float64, ttl time.Duration, maxEntries int64) *Cache {
	return &Cache{rdb: rdb, embedder: embedder, threshold: threshold, ttl: ttl, maxEntries: maxEntries}
}

type entry struct {
	Vector   Vector                `json:"v"`
	Response provider.ChatResponse `json:"r"`
}

// Cacheable reports whether a request may be served from or stored in the
// cache: sampled requests (temperature > 0) are not.
func Cacheable(req provider.ChatRequest) bool {
	last := req.Messages[len(req.Messages)-1]
	return last.Role == "user" && (req.Temperature == nil || *req.Temperature == 0)
}

func contextKey(req provider.ChatRequest) string {
	h := sha256.New()
	fmt.Fprintf(h, "%s\x00%d\x00", req.Model, req.MaxTokens)
	for _, m := range req.Messages[:len(req.Messages)-1] {
		fmt.Fprintf(h, "%s\x00%s\x00", m.Role, m.Content)
	}
	return "cache:" + hex.EncodeToString(h.Sum(nil)[:12])
}

func lastUserText(req provider.ChatRequest) string {
	return req.Messages[len(req.Messages)-1].Content
}

// Lookup returns the best cached response at or above the threshold, with
// its similarity, or nil on a miss.
func (c *Cache) Lookup(ctx context.Context, req provider.ChatRequest) (*provider.ChatResponse, float64, error) {
	key := contextKey(req)
	all, err := c.rdb.HGetAll(ctx, key+":entries").Result()
	if err != nil || len(all) == 0 {
		return nil, 0, err
	}

	query := c.embedder.Embed(lastUserText(req))
	var best *entry
	bestSim := -1.0
	for _, raw := range all {
		var e entry
		if json.Unmarshal([]byte(raw), &e) != nil {
			continue
		}
		if sim := Cosine(query, e.Vector); sim > bestSim {
			bestSim, best = sim, &e
		}
	}
	if best == nil || bestSim < c.threshold {
		return nil, bestSim, nil
	}
	resp := best.Response
	return &resp, bestSim, nil
}

// Store saves resp for req, keeping at most maxEntries per context.
func (c *Cache) Store(ctx context.Context, req provider.ChatRequest, resp *provider.ChatResponse) error {
	text := lastUserText(req)
	vec := c.embedder.Embed(text)
	if len(vec) == 0 {
		return nil
	}
	data, err := json.Marshal(entry{Vector: vec, Response: *resp})
	if err != nil {
		return err
	}

	key := contextKey(req)
	sum := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(text))))
	id := hex.EncodeToString(sum[:8])

	pipe := c.rdb.TxPipeline()
	pipe.HSet(ctx, key+":entries", id, data)
	pipe.ZAdd(ctx, key+":order", redis.Z{Score: float64(time.Now().UnixNano()), Member: id})
	pipe.Expire(ctx, key+":entries", c.ttl)
	pipe.Expire(ctx, key+":order", c.ttl)
	if _, err := pipe.Exec(ctx); err != nil {
		return err
	}

	// Evict the oldest entries beyond the limit.
	n, err := c.rdb.ZCard(ctx, key+":order").Result()
	if err != nil || n <= c.maxEntries {
		return err
	}
	old, err := c.rdb.ZPopMin(ctx, key+":order", n-c.maxEntries).Result()
	if err != nil {
		return err
	}
	ids := make([]string, 0, len(old))
	for _, z := range old {
		ids = append(ids, z.Member.(string))
	}
	return c.rdb.HDel(ctx, key+":entries", ids...).Err()
}
