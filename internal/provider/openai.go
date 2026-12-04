package provider

import (
	"context"
	"net/http"
	"strings"
	"time"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
)

// OpenAI talks to the OpenAI chat completions API, or any API compatible
// with it (set BaseURL).
type OpenAI struct {
	APIKey  string
	BaseURL string
	Client  *http.Client
}

func NewOpenAI(apiKey, baseURL string) *OpenAI {
	if baseURL == "" {
		baseURL = "https://api.openai.com/v1"
	}
	return &OpenAI{
		APIKey:  apiKey,
		BaseURL: strings.TrimRight(baseURL, "/"),
		Client:  &http.Client{Timeout: 60 * time.Second, Transport: otelhttp.NewTransport(http.DefaultTransport)},
	}
}

func (o *OpenAI) Name() string { return "openai" }

func (o *OpenAI) Chat(ctx context.Context, req ChatRequest) (*ChatResponse, error) {
	var resp ChatResponse
	headers := map[string]string{"Authorization": "Bearer " + o.APIKey}
	if err := doJSON(ctx, o.Client, o.Name(), o.BaseURL+"/chat/completions", headers, req, &resp); err != nil {
		return nil, err
	}
	resp.Provider = o.Name()
	if resp.Usage.TotalTokens == 0 {
		resp.Usage = estimateUsage(req, resp.Choices)
	}
	return &resp, nil
}

func estimateUsage(req ChatRequest, choices []Choice) Usage {
	prompt := EstimateTokens(PromptText(req.Messages))
	completion := 0
	for _, c := range choices {
		completion += EstimateTokens(c.Message.Content)
	}
	return Usage{PromptTokens: prompt, CompletionTokens: completion, TotalTokens: prompt + completion}
}
