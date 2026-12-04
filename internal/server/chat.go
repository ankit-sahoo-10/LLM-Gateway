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
)

const maxBodyBytes = 1 << 20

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

	start := time.Now()
	resp, err := s.router.Chat(r.Context(), req)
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
		if status >= 500 {
			slog.Error("chat failed", "model", req.Model, "err", err)
		}
		writeError(w, status, typ, err.Error())
		return
	}

	metrics.ObserveChat(resp.Provider, resp.Model, "200", elapsed, resp.Usage.PromptTokens, resp.Usage.CompletionTokens)
	writeJSON(w, http.StatusOK, resp)
}
