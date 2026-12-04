package server

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"time"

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
	span.SetAttributes(
		attribute.String("gen_ai.system", resp.Provider),
		attribute.String("gen_ai.response.model", resp.Model),
		attribute.Int("gen_ai.usage.input_tokens", resp.Usage.PromptTokens),
		attribute.Int("gen_ai.usage.output_tokens", resp.Usage.CompletionTokens),
		attribute.Float64("gateway.cost_usd", metrics.Cost(resp.Model, resp.Usage.PromptTokens, resp.Usage.CompletionTokens)),
	)
	writeJSON(w, http.StatusOK, resp)
}
