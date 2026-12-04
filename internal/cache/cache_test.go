package cache

import (
	"context"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/ankit-sahoo-10/LLM-Gateway/internal/provider"
	"github.com/redis/go-redis/v9"
)

func TestEmbeddingSimilarity(t *testing.T) {
	e := HashEmbedder{}
	same := Cosine(e.Embed("What's the capital of France?"), e.Embed("capital of france"))
	if same < 0.99 {
		t.Fatalf("rewording similarity = %v, want ~1", same)
	}
	close := Cosine(e.Embed("explain how a redis token bucket works"), e.Embed("explain how the token bucket in redis works"))
	if close < 0.8 {
		t.Fatalf("paraphrase similarity = %v, want >= 0.8", close)
	}
	diff := Cosine(e.Embed("capital of France"), e.Embed("capital of Germany"))
	if diff > 0.7 {
		t.Fatalf("different question similarity = %v, want low", diff)
	}
}

func newCache(t *testing.T, maxEntries int64) *Cache {
	t.Helper()
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	return New(rdb, HashEmbedder{}, 0.9, time.Hour, maxEntries)
}

func chat(model string, msgs ...string) provider.ChatRequest {
	req := provider.ChatRequest{Model: model}
	for i, m := range msgs {
		role := "user"
		if i%2 == 1 {
			role = "assistant"
		}
		req.Messages = append(req.Messages, provider.Message{Role: role, Content: m})
	}
	return req
}

func TestLookupAndStore(t *testing.T) {
	c := newCache(t, 10)
	ctx := context.Background()
	resp := &provider.ChatResponse{ID: "r1", Choices: []provider.Choice{{Message: provider.Message{Content: "Paris"}}}}

	if err := c.Store(ctx, chat("mock-1", "What is the capital of France?"), resp); err != nil {
		t.Fatal(err)
	}

	got, sim, err := c.Lookup(ctx, chat("mock-1", "capital of france"))
	if err != nil || got == nil || got.ID != "r1" || sim < 0.9 {
		t.Fatalf("expected hit, got %v sim=%v err=%v", got, sim, err)
	}
	if got, _, _ := c.Lookup(ctx, chat("mock-1", "capital of germany")); got != nil {
		t.Fatal("different question must miss")
	}
	if got, _, _ := c.Lookup(ctx, chat("mock-2", "capital of france")); got != nil {
		t.Fatal("different model must miss")
	}
	if got, _, _ := c.Lookup(ctx, chat("mock-1", "hi", "hello", "capital of france")); got != nil {
		t.Fatal("different conversation must miss")
	}
}

func TestEviction(t *testing.T) {
	c := newCache(t, 2)
	ctx := context.Background()
	for i, q := range []string{"first question about go", "second question about redis", "third question about lua"} {
		_ = c.Store(ctx, chat("m", q), &provider.ChatResponse{ID: string(rune('a' + i))})
	}
	if got, _, _ := c.Lookup(ctx, chat("m", "first question about go")); got != nil {
		t.Fatal("oldest entry should be evicted")
	}
	if got, _, _ := c.Lookup(ctx, chat("m", "third question about lua")); got == nil {
		t.Fatal("newest entry should be kept")
	}
}

func TestCacheable(t *testing.T) {
	warm := 0.7
	req := chat("m", "hi")
	if !Cacheable(req) {
		t.Fatal("default temperature should be cacheable")
	}
	req.Temperature = &warm
	if Cacheable(req) {
		t.Fatal("sampled request should not be cached")
	}
}
