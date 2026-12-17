// Package ollama holds the HTTP plumbing shared by the embedding and chat
// clients: JSON POSTs to the local Ollama server with timeouts, and error
// messages that tell the user exactly what to do.
package ollama

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"
)

// DefaultURL is where Ollama listens by default.
const DefaultURL = "http://localhost:11434"

// Error explains a failed Ollama call in terms the user can act on.
type Error struct {
	Msg string
	Err error
}

func (e *Error) Error() string {
	if e.Err != nil {
		return e.Msg + ": " + e.Err.Error()
	}
	return e.Msg
}

func (e *Error) Unwrap() error { return e.Err }

// PostJSON sends body to baseURL+path and decodes the JSON reply into out.
// The timeout covers the whole request. model is used only to word errors.
func PostJSON(ctx context.Context, baseURL, path, model string, timeout time.Duration, body, out any) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	buf, err := json.Marshal(body)
	if err != nil {
		return err
	}
	url := strings.TrimRight(baseURL, "/") + path
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(buf))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return transportError(ctx, baseURL, path, timeout, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return transportError(ctx, baseURL, path, timeout, err)
	}
	if resp.StatusCode != http.StatusOK {
		return statusError(resp.StatusCode, data, model)
	}
	if err := json.Unmarshal(data, out); err != nil {
		return &Error{Msg: fmt.Sprintf("unexpected reply from Ollama %s", path), Err: err}
	}
	return nil
}

func transportError(ctx context.Context, baseURL, path string, timeout time.Duration, err error) error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return &Error{Msg: fmt.Sprintf("Ollama %s timed out after %s (the model may still be loading; try again)", path, timeout)}
	}
	var opErr *net.OpError
	if errors.As(err, &opErr) || strings.Contains(err.Error(), "connection refused") {
		return &Error{Msg: fmt.Sprintf("cannot reach Ollama at %s: is it running? Start it with `ollama serve`", baseURL), Err: err}
	}
	return &Error{Msg: fmt.Sprintf("Ollama %s request failed", path), Err: err}
}

func statusError(code int, body []byte, model string) error {
	var e struct {
		Error string `json:"error"`
	}
	_ = json.Unmarshal(body, &e)
	msg := e.Error
	if msg == "" {
		msg = strings.TrimSpace(string(body))
	}
	if code == http.StatusNotFound || strings.Contains(msg, "not found") {
		return &Error{Msg: fmt.Sprintf("model %q is not available in Ollama. Pull it with:  ollama pull %s", model, model)}
	}
	return &Error{Msg: fmt.Sprintf("Ollama returned HTTP %d: %s", code, msg)}
}

// Status reports whether Ollama is reachable and which models it has.
type Status struct {
	Reachable bool     `json:"reachable"`
	Models    []string `json:"models"`
	Error     string   `json:"error,omitempty"`
}

// Has reports whether a model is pulled; "name" matches "name:latest".
func (s Status) Has(model string) bool {
	for _, m := range s.Models {
		if m == model || m == model+":latest" || strings.TrimSuffix(m, ":latest") == model {
			return true
		}
	}
	return false
}

// Check asks Ollama for its model list, with a short timeout.
func Check(ctx context.Context, baseURL string) Status {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(baseURL, "/")+"/api/tags", nil)
	if err != nil {
		return Status{Error: err.Error()}
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return Status{Error: fmt.Sprintf("cannot reach Ollama at %s: is it running? Start it with `ollama serve`", baseURL)}
	}
	defer resp.Body.Close()
	var tags struct {
		Models []struct {
			Name string `json:"name"`
		} `json:"models"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&tags); err != nil {
		return Status{Reachable: true, Error: "unexpected /api/tags reply: " + err.Error()}
	}
	st := Status{Reachable: true, Models: []string{}}
	for _, m := range tags.Models {
		st.Models = append(st.Models, m.Name)
	}
	return st
}

// RequireModels returns an error naming the exact `ollama pull` commands
// needed if Ollama is down or any model is missing.
func RequireModels(ctx context.Context, baseURL string, models ...string) error {
	if len(models) == 0 {
		return nil
	}
	st := Check(ctx, baseURL)
	if !st.Reachable {
		return errors.New(st.Error)
	}
	var missing []string
	for _, m := range models {
		if !st.Has(m) {
			missing = append(missing, "  ollama pull "+m)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("missing Ollama model(s). Run:\n%s", strings.Join(missing, "\n"))
	}
	return nil
}

// Unload asks Ollama to free a model's memory now (keep_alive 0), so the
// next call measures a cold load. Embedding models are unloaded through
// /api/embed, chat models through /api/generate.
func Unload(ctx context.Context, baseURL, model string, embedding bool) error {
	var out map[string]any
	if embedding {
		return PostJSON(ctx, baseURL, "/api/embed", model, 30*time.Second,
			map[string]any{"model": model, "input": "unload", "keep_alive": 0}, &out)
	}
	return PostJSON(ctx, baseURL, "/api/generate", model, 30*time.Second,
		map[string]any{"model": model, "keep_alive": 0}, &out)
}

// loadFailure matches Ollama errors that mean a model could not be loaded.
var loadFailure = []string{"memory", "failed to load", "unable to load", "llama runner", "cuda", "out of vram", "timed out"}

// WithLoadHint adds a smaller-model suggestion to errors that look like
// the chat model failed to load (usually not enough free RAM or VRAM).
func WithLoadHint(err error, model string) error {
	if err == nil {
		return nil
	}
	msg := strings.ToLower(err.Error())
	for _, s := range loadFailure {
		if strings.Contains(msg, s) {
			if strings.HasPrefix(model, "qwen3:") && model != "qwen3:4b" && model != "qwen3:1.7b" {
				return fmt.Errorf("%w\nIf %s cannot load on this machine (not enough free memory), try qwen3:4b:  ollama pull qwen3:4b  and run with  --chat-model qwen3:4b", err, model)
			}
			return fmt.Errorf("%w\nIf %s cannot load on this machine (not enough free memory), try a smaller model with --chat-model", err, model)
		}
	}
	return err
}
