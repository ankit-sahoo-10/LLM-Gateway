package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/redis/go-redis/v9"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"

	"github.com/ankit-sahoo-10/LLM-Gateway/internal/cache"
	"github.com/ankit-sahoo-10/LLM-Gateway/internal/config"
	"github.com/ankit-sahoo-10/LLM-Gateway/internal/metrics"
	"github.com/ankit-sahoo-10/LLM-Gateway/internal/provider"
	"github.com/ankit-sahoo-10/LLM-Gateway/internal/ratelimit"
	"github.com/ankit-sahoo-10/LLM-Gateway/internal/router"
	"github.com/ankit-sahoo-10/LLM-Gateway/internal/server"
	"github.com/ankit-sahoo-10/LLM-Gateway/internal/tracing"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	slog.SetDefault(logger)

	cfg := config.Load()

	shutdownTracing, err := tracing.Setup(context.Background(), "llm-gateway")
	if err != nil {
		slog.Error("tracing setup failed", "err", err)
		os.Exit(1)
	}
	defer func() { _ = shutdownTracing(context.Background()) }()
	var opts server.Options
	if cfg.RedisAddr != "" {
		rdb := redis.NewClient(&redis.Options{Addr: cfg.RedisAddr, PoolSize: 100})
		defer rdb.Close()
		limiter := ratelimit.New(rdb, int64(cfg.RateLimitCapacity), cfg.RateLimitRate)
		opts.RateLimit = ratelimit.Middleware(limiter, cfg.RateLimitFailOpen, metrics.RateLimited.Inc)
		slog.Info("rate limiting enabled", "capacity", cfg.RateLimitCapacity, "refill_per_sec", cfg.RateLimitRate)

		if cfg.CacheEnabled {
			opts.Cache = cache.New(rdb, cache.HashEmbedder{}, cfg.CacheThreshold, cfg.CacheTTL, int64(cfg.CacheMaxEntries))
			slog.Info("semantic cache enabled", "threshold", cfg.CacheThreshold, "ttl", cfg.CacheTTL)
		}
	} else {
		slog.Warn("REDIS_ADDR not set, rate limiting and caching disabled")
	}

	srv := server.New(buildRouter(cfg), opts)

	httpServer := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           otelhttp.NewHandler(srv.Handler(), "gateway", otelhttp.WithFilter(traced)),
		ReadHeaderTimeout: 5 * time.Second,
	}

	go func() {
		slog.Info("gateway listening", "port", cfg.Port)
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error("server failed", "err", err)
			os.Exit(1)
		}
	}()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	<-ctx.Done()

	slog.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancel()
	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		slog.Error("shutdown failed", "err", err)
	}
}

// buildRouter registers each provider that has credentials configured.
func buildRouter(cfg config.Config) *router.Router {
	rt := router.New(cfg.FallbackModel)
	if cfg.OpenAIKey != "" {
		rt.Register(provider.NewOpenAI(cfg.OpenAIKey, cfg.OpenAIBaseURL), "gpt-", "o1", "o3", "o4")
		slog.Info("provider enabled", "provider", "openai")
	}
	if cfg.GeminiKey != "" {
		rt.Register(provider.NewGemini(cfg.GeminiKey, cfg.GeminiBaseURL), "gemini-")
		slog.Info("provider enabled", "provider", "gemini")
	}
	if cfg.MockEnabled {
		rt.Register(&provider.Mock{Latency: cfg.MockLatency}, "mock")
		slog.Info("provider enabled", "provider", "mock")
	}
	return rt
}

// traced skips health checks and Prometheus scrapes so traces show real traffic.
func traced(r *http.Request) bool {
	return r.URL.Path != "/healthz" && r.URL.Path != "/metrics"
}
