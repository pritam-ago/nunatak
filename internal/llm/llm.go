// Package llm is a client for Ollama's /api/chat endpoint.
package llm

import (
	"context"
	"regexp"
	"strings"
	"time"

	"github.com/pritam-ago/nunatak/internal/ollama"
)

// Timeout bounds every chat request.
const Timeout = 120 * time.Second

// Chatter answers a single-turn prompt. The answer engine depends on this
// interface so tests can use a fake model.
type Chatter interface {
	Chat(ctx context.Context, system, user string) (string, error)
}

// Client talks to one Ollama chat model.
type Client struct {
	BaseURL string
	Model   string
	// KeepAlive is how long Ollama keeps the model loaded ("30m"); empty uses the server default.
	KeepAlive string
}

// New returns a chat client.
func New(baseURL, model string) *Client { return &Client{BaseURL: baseURL, Model: model} }

type message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

var thinkBlock = regexp.MustCompile(`(?s)<think>.*?</think>`)

// Chat sends a system and user message without streaming or thinking, at
// temperature 0, and returns the reply text.
func (c *Client) Chat(ctx context.Context, system, user string) (string, error) {
	req := map[string]any{
		"model":    c.Model,
		"stream":   false,
		"think":    false,
		"messages": []message{{Role: "system", Content: system}, {Role: "user", Content: user}},
		"options":  map[string]any{"temperature": 0, "seed": 42},
	}
	if c.KeepAlive != "" {
		req["keep_alive"] = c.KeepAlive
	}
	var resp struct {
		Message message `json:"message"`
	}
	if err := ollama.PostJSON(ctx, c.BaseURL, "/api/chat", c.Model, Timeout, req, &resp); err != nil {
		return "", ollama.WithLoadHint(err, c.Model)
	}
	// Belt and braces: drop any reasoning block a model emits anyway.
	out := thinkBlock.ReplaceAllString(resp.Message.Content, "")
	return strings.TrimSpace(out), nil
}
