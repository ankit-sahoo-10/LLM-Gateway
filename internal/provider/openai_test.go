package provider

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestOpenAIChat(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chat/completions" || r.Header.Get("Authorization") != "Bearer sk-test" {
			http.Error(w, "bad request", http.StatusUnauthorized)
			return
		}
		var req ChatRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		_ = json.NewEncoder(w).Encode(ChatResponse{
			ID: "chatcmpl-1", Object: "chat.completion", Model: req.Model,
			Choices: []Choice{{Message: Message{Role: "assistant", Content: "hi there"}, FinishReason: "stop"}},
			Usage:   Usage{PromptTokens: 5, CompletionTokens: 2, TotalTokens: 7},
		})
	}))
	defer upstream.Close()

	p := NewOpenAI("sk-test", upstream.URL)
	resp, err := p.Chat(context.Background(), ChatRequest{Model: "gpt-4o-mini", Messages: []Message{{Role: "user", Content: "hello"}}})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Provider != "openai" || resp.Choices[0].Message.Content != "hi there" || resp.Usage.TotalTokens != 7 {
		t.Fatalf("unexpected response: %+v", resp)
	}
}

func TestOpenAIErrorStatus(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, `{"error":"slow down"}`, http.StatusTooManyRequests)
	}))
	defer upstream.Close()

	_, err := NewOpenAI("k", upstream.URL).Chat(context.Background(), ChatRequest{Model: "gpt-4o", Messages: []Message{{Role: "user", Content: "x"}}})
	var perr *Error
	if !errors.As(err, &perr) || perr.Status != http.StatusTooManyRequests {
		t.Fatalf("want 429 provider error, got %v", err)
	}
}
