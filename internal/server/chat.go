package server

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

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

	resp, err := s.router.Chat(r.Context(), req)
	if err != nil {
		if errors.Is(err, router.ErrUnknownModel) {
			writeError(w, http.StatusNotFound, "model_not_found", err.Error())
			return
		}
		var perr *provider.Error
		if errors.As(err, &perr) {
			writeError(w, perr.Status, "upstream_error", perr.Error())
			return
		}
		slog.Error("chat failed", "model", req.Model, "err", err)
		writeError(w, http.StatusBadGateway, "upstream_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, resp)
}
