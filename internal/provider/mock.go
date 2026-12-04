package provider

import (
	"context"
	"fmt"
	"time"
)

// Mock answers locally without calling any API. It is used for development,
// tests and load testing the gateway itself.
type Mock struct {
	Latency time.Duration
}

func (m *Mock) Name() string { return "mock" }

func (m *Mock) Chat(ctx context.Context, req ChatRequest) (*ChatResponse, error) {
	if m.Latency > 0 {
		select {
		case <-time.After(m.Latency):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}

	last := req.Messages[len(req.Messages)-1].Content
	if len(last) > 200 {
		last = last[:200]
	}
	content := fmt.Sprintf("Mock response to: %s", last)

	prompt := EstimateTokens(PromptText(req.Messages))
	completion := EstimateTokens(content)
	now := time.Now()
	return &ChatResponse{
		ID:       fmt.Sprintf("mock-%d", now.UnixNano()),
		Object:   "chat.completion",
		Created:  now.Unix(),
		Model:    req.Model,
		Provider: m.Name(),
		Choices: []Choice{{
			Index:        0,
			Message:      Message{Role: "assistant", Content: content},
			FinishReason: "stop",
		}},
		Usage: Usage{PromptTokens: prompt, CompletionTokens: completion, TotalTokens: prompt + completion},
	}, nil
}
