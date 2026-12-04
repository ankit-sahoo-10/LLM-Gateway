// Package router picks a provider for each request based on the model name
// and retries on a fallback model when the first provider fails.
package router

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/ankit-sahoo-10/LLM-Gateway/internal/provider"
)

// ErrUnknownModel means no registered provider serves the requested model.
var ErrUnknownModel = errors.New("no provider for model")

type route struct {
	prefix   string
	provider provider.Provider
}

type Router struct {
	routes        []route
	fallbackModel string
}

func New(fallbackModel string) *Router {
	return &Router{fallbackModel: fallbackModel}
}

// Register sends every model starting with one of prefixes to p.
func (r *Router) Register(p provider.Provider, prefixes ...string) {
	for _, pre := range prefixes {
		r.routes = append(r.routes, route{prefix: pre, provider: p})
	}
}

// Resolve returns the provider whose prefix is the longest match for model.
func (r *Router) Resolve(model string) (provider.Provider, error) {
	var best provider.Provider
	bestLen := -1
	for _, rt := range r.routes {
		if strings.HasPrefix(model, rt.prefix) && len(rt.prefix) > bestLen {
			best, bestLen = rt.provider, len(rt.prefix)
		}
	}
	if best == nil {
		return nil, fmt.Errorf("%w %q", ErrUnknownModel, model)
	}
	return best, nil
}

// Models lists the registered prefixes, for the /v1/models endpoint.
func (r *Router) Models() map[string]string {
	out := make(map[string]string, len(r.routes))
	for _, rt := range r.routes {
		out[rt.prefix] = rt.provider.Name()
	}
	return out
}

// Chat sends req to its provider. If that fails with a retryable error and a
// fallback model is configured, it tries the fallback once.
func (r *Router) Chat(ctx context.Context, req provider.ChatRequest) (*provider.ChatResponse, error) {
	p, err := r.Resolve(req.Model)
	if err != nil {
		return nil, err
	}
	resp, err := p.Chat(ctx, req)
	if err == nil || !retryable(err) || r.fallbackModel == "" || r.fallbackModel == req.Model {
		return resp, err
	}

	fp, ferr := r.Resolve(r.fallbackModel)
	if ferr != nil {
		return nil, err
	}
	fallbackReq := req
	fallbackReq.Model = r.fallbackModel
	resp, ferr = fp.Chat(ctx, fallbackReq)
	if ferr != nil {
		return nil, errors.Join(err, ferr)
	}
	return resp, nil
}

func retryable(err error) bool {
	var perr *provider.Error
	if errors.As(err, &perr) {
		return perr.Status == http.StatusTooManyRequests || perr.Status >= 500
	}
	return !errors.Is(err, context.Canceled)
}
