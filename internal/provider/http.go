package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
)

// doJSON posts body as JSON and decodes a 2xx response into out. Non-2xx
// responses become *Error carrying the upstream status.
func doJSON(ctx context.Context, client *http.Client, name, url string, headers map[string]string, body, out any) error {
	payload, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}

	resp, err := client.Do(req)
	if err != nil {
		return &Error{Provider: name, Status: http.StatusBadGateway, Message: err.Error()}
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(io.LimitReader(resp.Body, 10<<20))
	if err != nil {
		return &Error{Provider: name, Status: http.StatusBadGateway, Message: err.Error()}
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return &Error{Provider: name, Status: upstreamStatus(resp.StatusCode), Message: truncate(string(data), 300)}
	}
	if err := json.Unmarshal(data, out); err != nil {
		return &Error{Provider: name, Status: http.StatusBadGateway, Message: fmt.Sprintf("bad response: %v", err)}
	}
	return nil
}

// upstreamStatus maps an upstream status to what the gateway returns: client
// errors and rate limits pass through, everything else is a bad gateway.
func upstreamStatus(code int) int {
	if code == http.StatusTooManyRequests || (code >= 400 && code < 500) {
		return code
	}
	return http.StatusBadGateway
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}
