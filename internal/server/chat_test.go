package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/ankit-sahoo-10/LLM-Gateway/internal/cache"
	"github.com/ankit-sahoo-10/LLM-Gateway/internal/provider"
	"github.com/ankit-sahoo-10/LLM-Gateway/internal/router"
	"github.com/redis/go-redis/v9"
)

func newTestServer() *Server {
	rt := router.New("")
	rt.Register(&provider.Mock{}, "mock")
	return New(rt, Options{})
}

func post(t *testing.T, h http.Handler, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestChatMock(t *testing.T) {
	srv := newTestServer()
	rec := post(t, srv.Handler(), `{"model":"mock-1","messages":[{"role":"user","content":"hello"}]}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body)
	}
	var resp provider.ChatResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Provider != "mock" || resp.Choices[0].Message.Content != "Mock response to: hello" {
		t.Fatalf("unexpected response: %+v", resp)
	}
	if resp.Usage.TotalTokens == 0 {
		t.Fatal("usage not set")
	}
}

func TestChatValidation(t *testing.T) {
	srv := newTestServer()
	cases := map[string]string{
		"bad json":    `{`,
		"no model":    `{"messages":[{"role":"user","content":"hi"}]}`,
		"no messages": `{"model":"mock-1","messages":[]}`,
		"bad role":    `{"model":"mock-1","messages":[{"role":"robot","content":"hi"}]}`,
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			if rec := post(t, srv.Handler(), body); rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400", rec.Code)
			}
		})
	}
}

func TestChatUnknownModel(t *testing.T) {
	rec := post(t, newTestServer().Handler(), `{"model":"llama-3","messages":[{"role":"user","content":"hi"}]}`)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
}

func TestMetricsEndpoint(t *testing.T) {
	srv := newTestServer()
	post(t, srv.Handler(), `{"model":"mock-1","messages":[{"role":"user","content":"hello"}]}`)

	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	body := rec.Body.String()
	for _, want := range []string{
		`gateway_requests_total{model="mock-1",provider="mock",status="200"}`,
		`gateway_tokens_total{model="mock-1",provider="mock",type="completion"}`,
		`gateway_cost_usd_total{model="mock-1",provider="mock"}`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("metrics missing %s", want)
		}
	}
}

func TestChatCache(t *testing.T) {
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	defer rdb.Close()

	rt := router.New("")
	rt.Register(&provider.Mock{}, "mock")
	srv := New(rt, Options{Cache: cache.New(rdb, cache.HashEmbedder{}, 0.9, time.Hour, 100)})
	h := srv.Handler()

	first := post(t, h, `{"model":"mock-1","messages":[{"role":"user","content":"What is the capital of France?"}]}`)
	second := post(t, h, `{"model":"mock-1","messages":[{"role":"user","content":"capital of france"}]}`)
	if first.Header().Get("X-Cache") != "MISS" || second.Header().Get("X-Cache") != "HIT" {
		t.Fatalf("X-Cache = %q then %q, want MISS then HIT", first.Header().Get("X-Cache"), second.Header().Get("X-Cache"))
	}
	// The cached answer is the first one, not a new mock reply.
	if !strings.Contains(second.Body.String(), "What is the capital of France?") {
		t.Fatalf("expected cached body, got %s", second.Body)
	}

	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions",
		strings.NewReader(`{"model":"mock-1","messages":[{"role":"user","content":"capital of france"}]}`))
	req.Header.Set("Cache-Control", "no-cache")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Header().Get("X-Cache") != "" {
		t.Fatal("no-cache request should bypass the cache")
	}
}
