// Package server wires HTTP routes for the gateway.
package server

import (
	"encoding/json"
	"net/http"

	"github.com/ankit-sahoo-10/LLM-Gateway/internal/router"
)

type Server struct {
	mux    *http.ServeMux
	router *router.Router
}

func New(rt *router.Router) *Server {
	s := &Server{mux: http.NewServeMux(), router: rt}
	s.mux.HandleFunc("GET /healthz", s.handleHealth)
	s.mux.HandleFunc("GET /v1/models", s.handleModels)
	s.mux.HandleFunc("POST /v1/chat/completions", s.handleChat)
	return s
}

func (s *Server) Handler() http.Handler {
	return s.mux
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleModels(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"routes": s.router.Models()})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
