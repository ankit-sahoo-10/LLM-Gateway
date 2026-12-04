// Package server wires HTTP routes for the gateway.
package server

import (
	"encoding/json"
	"net/http"

	"github.com/ankit-sahoo-10/LLM-Gateway/internal/cache"
	"github.com/ankit-sahoo-10/LLM-Gateway/internal/router"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

type Server struct {
	mux    *http.ServeMux
	router *router.Router
	cache  *cache.Cache
}

// Options are optional pieces wired around the chat endpoint.
type Options struct {
	// RateLimit wraps the chat handler; nil disables rate limiting.
	RateLimit func(http.Handler) http.Handler
	// Cache serves repeat questions from Redis; nil disables caching.
	Cache *cache.Cache
}

func New(rt *router.Router, opts Options) *Server {
	s := &Server{mux: http.NewServeMux(), router: rt, cache: opts.Cache}

	var chat http.Handler = http.HandlerFunc(s.handleChat)
	if opts.RateLimit != nil {
		chat = opts.RateLimit(chat)
	}

	s.mux.HandleFunc("GET /healthz", s.handleHealth)
	s.mux.HandleFunc("GET /v1/models", s.handleModels)
	s.mux.Handle("GET /metrics", promhttp.Handler())
	s.mux.Handle("POST /v1/chat/completions", chat)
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
