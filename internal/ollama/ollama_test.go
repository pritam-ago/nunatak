package ollama

import (
	"errors"
	"strings"
	"testing"
)

func TestWithLoadHint(t *testing.T) {
	err := WithLoadHint(errors.New("Ollama returned HTTP 500: model requires more system memory (5.6 GiB) than is available (3.1 GiB)"), "qwen3:8b")
	if !strings.Contains(err.Error(), "qwen3:4b") || !strings.Contains(err.Error(), "--chat-model qwen3:4b") {
		t.Fatalf("no hint: %v", err)
	}
	if err := WithLoadHint(errors.New("model \"x\" is not available"), "qwen3:8b"); strings.Contains(err.Error(), "qwen3:4b") {
		t.Fatalf("hint on unrelated error: %v", err)
	}
}

func TestStatusHas(t *testing.T) {
	s := Status{Models: []string{"qwen3:8b", "nomic-embed-text:latest"}}
	if !s.Has("nomic-embed-text") || !s.Has("qwen3:8b") || s.Has("qwen3:4b") {
		t.Fatal("Has")
	}
}
