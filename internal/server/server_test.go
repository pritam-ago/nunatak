package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/pritam-ago/nunatak/internal/answer"
	"github.com/pritam-ago/nunatak/internal/ollama"
)

type fakeAsker struct{}

func (fakeAsker) Ask(_ context.Context, q string) (answer.Response, error) {
	return answer.Response{Question: q, Answer: answer.RefusalText, Refused: true, Citations: []answer.Citation{}}, nil
}

func testServer() http.Handler {
	s := New(fakeAsker{}, Config{ChatModel: "qwen3:8b", EmbedModel: "nomic-embed-text", Stats: func() (int, []string) { return 3, []string{"a"} }})
	s.Status = func(*http.Request) ollama.Status {
		return ollama.Status{Reachable: true, Models: []string{"qwen3:8b", "nomic-embed-text:latest"}}
	}
	return s.Handler()
}

func TestAsk(t *testing.T) {
	rec := httptest.NewRecorder()
	testServer().ServeHTTP(rec, httptest.NewRequest("POST", "/api/ask", strings.NewReader(`{"question":"diesel?"}`)))
	if rec.Code != 200 {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	var r map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &r); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"answer", "refused", "safety", "citations", "top_score", "latency_ms"} {
		if _, ok := r[k]; !ok {
			t.Errorf("response missing %q", k)
		}
	}
}

func TestAskRejectsEmpty(t *testing.T) {
	rec := httptest.NewRecorder()
	testServer().ServeHTTP(rec, httptest.NewRequest("POST", "/api/ask", strings.NewReader(`{"question":"  "}`)))
	if rec.Code != 400 {
		t.Fatalf("status %d", rec.Code)
	}
}

func TestHealthAndUI(t *testing.T) {
	h := testServer()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/health", nil))
	if !strings.Contains(rec.Body.String(), `"ok":true`) {
		t.Fatalf("health: %s", rec.Body)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	body := rec.Body.String()
	if rec.Code != 200 || !strings.Contains(body, "Offline ✓") {
		t.Fatalf("index: %d", rec.Code)
	}
	if strings.Contains(body, "http://") || strings.Contains(body, "https://") {
		t.Fatal("UI references an external URL")
	}
}
