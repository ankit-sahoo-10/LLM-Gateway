package server

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/ankit-sahoo-10/LLM-Gateway/internal/cache"
	"github.com/ankit-sahoo-10/LLM-Gateway/internal/metrics"
	"github.com/ankit-sahoo-10/LLM-Gateway/internal/provider"
	"github.com/ankit-sahoo-10/LLM-Gateway/internal/router"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

const maxBodyBytes = 1 << 20

var tracer = otel.Tracer("github.com/ankit-sahoo-10/LLM-Gateway/server")

type errorBody struct {
	Error errorDetail `json:"error"`
}

type errorDetail struct {
	Message string `json:"message"`
	Type    string `json:"type"`
}

func writeError(w http.ResponseWriter, status int, typ, msg string) {
	writeJSON(w, status, errorBody{Error: errorDetail{Message: msg, Type: typ}})
}

func (s *Server) handleChat(w http.ResponseWriter, r *http.Request) {
	var req provider.ChatRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	if err := dec.Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid JSON body: "+err.Error())
		return
	}
	if err := req.Validate(); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}

	ctx, span := tracer.Start(r.Context(), "llm.chat", trace.WithAttributes(
		attribute.String("gen_ai.request.model", req.Model),
		attribute.Int("gen_ai.request.max_tokens", req.MaxTokens),
		attribute.Int("gateway.messages", len(req.Messages)),
	))
	defer span.End()

	start := time.Now()
	useCache := s.cache != nil && cache.Cacheable(req) && r.Header.Get("Cache-Control") != "no-cache"
	if useCache {
		if cached := s.lookupCache(ctx, w, req); cached != nil {
			span.SetAttributes(attribute.Bool("gateway.cache_hit", true))
			metrics.Requests.WithLabelValues("cache", req.Model, "200").Inc()
			metrics.Latency.WithLabelValues("cache", req.Model).Observe(time.Since(start).Seconds())
			writeJSON(w, http.StatusOK, cached)
			return
		}
	}

	resp, err := s.router.Chat(ctx, req)
	elapsed := time.Since(start)

	if err != nil {
		status, typ := http.StatusBadGateway, "upstream_error"
		var perr *provider.Error
		switch {
		case errors.Is(err, router.ErrUnknownModel):
			status, typ = http.StatusNotFound, "model_not_found"
		case errors.As(err, &perr):
			status = perr.Status
		}
		providerName, model := "unknown", "unknown"
		if p, rerr := s.router.Resolve(req.Model); rerr == nil {
			providerName, model = p.Name(), req.Model
		}
		metrics.ObserveChat(providerName, model, strconv.Itoa(status), elapsed, 0, 0)
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		span.SetAttributes(attribute.Int("http.response.status_code", status))
		if status >= 500 {
			slog.Error("chat failed", "model", req.Model, "err", err)
		}
		writeError(w, status, typ, err.Error())
		return
	}

	metrics.ObserveChat(resp.Provider, resp.Model, "200", elapsed, resp.Usage.PromptTokens, resp.Usage.CompletionTokens)
	if useCache {
		// Store under the requested model so the next lookup finds it.
		if err := s.cache.Store(ctx, req, resp); err != nil {
			slog.Warn("cache store failed", "err", err)
		}
	}
	span.SetAttributes(
		attribute.String("gen_ai.system", resp.Provider),
		attribute.String("gen_ai.response.model", resp.Model),
		attribute.Int("gen_ai.usage.input_tokens", resp.Usage.PromptTokens),
		attribute.Int("gen_ai.usage.output_tokens", resp.Usage.CompletionTokens),
		attribute.Float64("gateway.cost_usd", metrics.Cost(resp.Model, resp.Usage.PromptTokens, resp.Usage.CompletionTokens)),
	)
	writeJSON(w, http.StatusOK, resp)
}

// lookupCache returns a cached answer and sets the X-Cache headers, or nil
// on a miss. Cache errors are logged and treated as a miss.
func (s *Server) lookupCache(ctx context.Context, w http.ResponseWriter, req provider.ChatRequest) *provider.ChatResponse {
	ctx, span := tracer.Start(ctx, "cache.lookup")
	defer span.End()

	cached, sim, err := s.cache.Lookup(ctx, req)
	if err != nil {
		slog.Warn("cache lookup failed", "err", err)
	}
	span.SetAttributes(attribute.Float64("gateway.cache_similarity", sim))
	if cached == nil {
		w.Header().Set("X-Cache", "MISS")
		metrics.CacheRequests.WithLabelValues(req.Model, "miss").Inc()
		return nil
	}

	w.Header().Set("X-Cache", "HIT")
	w.Header().Set("X-Cache-Similarity", strconv.FormatFloat(sim, 'f', 3, 64))
	metrics.CacheRequests.WithLabelValues(req.Model, "hit").Inc()
	metrics.CacheSavedUSD.WithLabelValues(req.Model).Add(
		metrics.Cost(cached.Model, cached.Usage.PromptTokens, cached.Usage.CompletionTokens))
	return cached
}
