package provider

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestToGeminiRequest(t *testing.T) {
	temp := 0.2
	got := toGeminiRequest(ChatRequest{
		Model: "gemini-2.5-flash",
		Messages: []Message{
			{Role: "system", Content: "be brief"},
			{Role: "user", Content: "hi"},
			{Role: "assistant", Content: "hello"},
			{Role: "user", Content: "how are you"},
		},
		MaxTokens:   64,
		Temperature: &temp,
	})
	if got.SystemInstruction == nil || got.SystemInstruction.Parts[0].Text != "be brief" {
		t.Fatalf("system instruction not set: %+v", got.SystemInstruction)
	}
	roles := []string{}
	for _, c := range got.Contents {
		roles = append(roles, c.Role)
	}
	if len(roles) != 3 || roles[0] != "user" || roles[1] != "model" || roles[2] != "user" {
		t.Fatalf("roles = %v", roles)
	}
	if got.GenerationConfig.MaxOutputTokens != 64 || *got.GenerationConfig.Temperature != 0.2 {
		t.Fatalf("generation config = %+v", got.GenerationConfig)
	}
}

func TestGeminiChat(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/models/gemini-2.5-flash:generateContent" || r.Header.Get("x-goog-api-key") != "g-key" {
			http.Error(w, "nope", http.StatusForbidden)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"candidates": []map[string]any{{
				"content":      map[string]any{"role": "model", "parts": []map[string]string{{"text": "Hi"}, {"text": "!"}}},
				"finishReason": "STOP",
			}},
			"usageMetadata": map[string]int{"promptTokenCount": 3, "candidatesTokenCount": 1, "totalTokenCount": 4},
		})
	}))
	defer upstream.Close()

	resp, err := NewGemini("g-key", upstream.URL).Chat(context.Background(),
		ChatRequest{Model: "gemini-2.5-flash", Messages: []Message{{Role: "user", Content: "hello"}}})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Choices[0].Message.Content != "Hi!" || resp.Choices[0].FinishReason != "stop" || resp.Usage.TotalTokens != 4 {
		t.Fatalf("unexpected response: %+v", resp)
	}
}
