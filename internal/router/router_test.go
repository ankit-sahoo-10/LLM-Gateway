package router

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/ankit-sahoo-10/LLM-Gateway/internal/provider"
)

type fakeProvider struct {
	name  string
	err   error
	calls int
}

func (f *fakeProvider) Name() string { return f.name }

func (f *fakeProvider) Chat(_ context.Context, req provider.ChatRequest) (*provider.ChatResponse, error) {
	f.calls++
	if f.err != nil {
		return nil, f.err
	}
	return &provider.ChatResponse{Model: req.Model, Provider: f.name}, nil
}

var msgs = []provider.Message{{Role: "user", Content: "hi"}}

func TestResolveLongestPrefix(t *testing.T) {
	r := New("")
	general := &fakeProvider{name: "general"}
	specific := &fakeProvider{name: "specific"}
	r.Register(general, "gpt-")
	r.Register(specific, "gpt-4o")

	cases := map[string]string{"gpt-3.5": "general", "gpt-4o-mini": "specific"}
	for model, want := range cases {
		p, err := r.Resolve(model)
		if err != nil || p.Name() != want {
			t.Fatalf("Resolve(%q) = %v, %v; want %s", model, p, err, want)
		}
	}
	if _, err := r.Resolve("claude-x"); !errors.Is(err, ErrUnknownModel) {
		t.Fatalf("want ErrUnknownModel, got %v", err)
	}
}

func TestFallbackOnRetryableError(t *testing.T) {
	r := New("mock-1")
	down := &fakeProvider{name: "gemini", err: &provider.Error{Provider: "gemini", Status: http.StatusServiceUnavailable}}
	mock := &fakeProvider{name: "mock"}
	r.Register(down, "gemini-")
	r.Register(mock, "mock")

	resp, err := r.Chat(context.Background(), provider.ChatRequest{Model: "gemini-2.5-flash", Messages: msgs})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Provider != "mock" || resp.Model != "mock-1" {
		t.Fatalf("fallback not used: %+v", resp)
	}
}

func TestNoFallbackOnClientError(t *testing.T) {
	r := New("mock-1")
	bad := &fakeProvider{name: "openai", err: &provider.Error{Provider: "openai", Status: http.StatusBadRequest}}
	mock := &fakeProvider{name: "mock"}
	r.Register(bad, "gpt-")
	r.Register(mock, "mock")

	if _, err := r.Chat(context.Background(), provider.ChatRequest{Model: "gpt-4o", Messages: msgs}); err == nil {
		t.Fatal("want error")
	}
	if mock.calls != 0 {
		t.Fatal("fallback should not run on a 400")
	}
}
