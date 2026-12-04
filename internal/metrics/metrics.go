// Package metrics exposes Prometheus metrics for gateway traffic: latency,
// token throughput, token counts and cost.
package metrics

import (
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

var (
	Requests = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "gateway_requests_total",
		Help: "Chat requests by provider, model and HTTP status.",
	}, []string{"provider", "model", "status"})

	Latency = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "gateway_request_duration_seconds",
		Help:    "Time to answer a chat request.",
		Buckets: []float64{0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10, 30},
	}, []string{"provider", "model"})

	TokensPerSecond = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "gateway_tokens_per_second",
		Help:    "Completion tokens per second of request time.",
		Buckets: []float64{5, 10, 25, 50, 100, 200, 500, 1000},
	}, []string{"provider", "model"})

	Tokens = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "gateway_tokens_total",
		Help: "Tokens processed, by type (prompt or completion).",
	}, []string{"provider", "model", "type"})

	CostUSD = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "gateway_cost_usd_total",
		Help: "Estimated spend in USD from the pricing table.",
	}, []string{"provider", "model"})

	CostPerRequest = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "gateway_cost_per_request_usd",
		Help:    "Estimated USD cost of each request.",
		Buckets: prometheus.ExponentialBuckets(1e-6, 4, 10),
	}, []string{"provider", "model"})

	CacheRequests = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "gateway_cache_requests_total",
		Help: "Semantic cache lookups by result (hit or miss).",
	}, []string{"model", "result"})

	CacheSavedUSD = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "gateway_cache_saved_usd_total",
		Help: "Estimated USD not spent because a cached answer was served.",
	}, []string{"model"})

	RateLimited = promauto.NewCounter(prometheus.CounterOpts{
		Name: "gateway_rate_limited_total",
		Help: "Requests rejected by the rate limiter.",
	})
)

// ObserveChat records one completed request.
func ObserveChat(provider, model, status string, d time.Duration, promptTokens, completionTokens int) {
	Requests.WithLabelValues(provider, model, status).Inc()
	Latency.WithLabelValues(provider, model).Observe(d.Seconds())
	if promptTokens == 0 && completionTokens == 0 {
		return
	}
	Tokens.WithLabelValues(provider, model, "prompt").Add(float64(promptTokens))
	Tokens.WithLabelValues(provider, model, "completion").Add(float64(completionTokens))
	if s := d.Seconds(); s > 0 {
		TokensPerSecond.WithLabelValues(provider, model).Observe(float64(completionTokens) / s)
	}
	cost := Cost(model, promptTokens, completionTokens)
	CostUSD.WithLabelValues(provider, model).Add(cost)
	CostPerRequest.WithLabelValues(provider, model).Observe(cost)
}
