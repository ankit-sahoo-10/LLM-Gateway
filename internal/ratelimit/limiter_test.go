package ratelimit

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
)

func newLimiter(t *testing.T, capacity int64, rate float64) (*Limiter, *miniredis.Miniredis) {
	t.Helper()
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	return New(rdb, capacity, rate), mr
}

func TestBurstThenReject(t *testing.T) {
	l, _ := newLimiter(t, 3, 0.001)
	ctx := context.Background()
	for i := range 3 {
		res, err := l.Allow(ctx, "a")
		if err != nil || !res.Allowed {
			t.Fatalf("request %d: %+v, %v", i, res, err)
		}
	}
	res, err := l.Allow(ctx, "a")
	if err != nil || res.Allowed || res.RetryAfter <= 0 {
		t.Fatalf("4th request should be rejected with a retry time: %+v, %v", res, err)
	}
	// Other clients have their own bucket.
	if res, _ := l.Allow(ctx, "b"); !res.Allowed {
		t.Fatal("client b should be allowed")
	}
}

func TestConcurrentRequestsNeverOverspend(t *testing.T) {
	l, _ := newLimiter(t, 50, 0.001)
	var allowed atomic.Int64
	var wg sync.WaitGroup
	for range 200 {
		wg.Go(func() {
			if res, err := l.Allow(context.Background(), "shared"); err == nil && res.Allowed {
				allowed.Add(1)
			}
		})
	}
	wg.Wait()
	if got := allowed.Load(); got != 50 {
		t.Fatalf("allowed %d requests, want exactly 50", got)
	}
}

func TestMiddleware(t *testing.T) {
	l, mr := newLimiter(t, 1, 0.001)
	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })

	var limited int
	h := Middleware(l, true, func() { limited++ })(ok)
	do := func() *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/", nil)
		req.Header.Set("Authorization", "Bearer client-1")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	if rec := do(); rec.Code != http.StatusOK || rec.Header().Get("X-RateLimit-Remaining") != "0" {
		t.Fatalf("first: %d %v", rec.Code, rec.Header())
	}
	if rec := do(); rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" || limited != 1 {
		t.Fatalf("second: %d %v", rec.Code, rec.Header())
	}

	// Redis down + fail open: requests pass.
	mr.Close()
	if rec := do(); rec.Code != http.StatusOK {
		t.Fatalf("fail open: %d", rec.Code)
	}
	// Fail closed: 503.
	rec := httptest.NewRecorder()
	Middleware(l, false, nil)(ok).ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("fail closed: %d", rec.Code)
	}
}

func TestClientID(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.RemoteAddr = "10.0.0.1:1234"
	if got := ClientID(r); got != "ip:10.0.0.1" {
		t.Fatalf("got %s", got)
	}
	r.Header.Set("Authorization", "Bearer secret")
	if got := ClientID(r); got[:4] != "key:" || len(got) != 20 {
		t.Fatalf("got %s", got)
	}
}
