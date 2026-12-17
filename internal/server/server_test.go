package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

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
	if rec.Code != 200 || !strings.Contains(body, "OFFLINE") || !strings.Contains(body, `type="module" src="js/main.js"`) {
		t.Fatalf("index: %d", rec.Code)
	}
	// Every asset is served from the binary, and none references the network.
	external := regexp.MustCompile(`(?i)(src|href)\s*=\s*"https?://|url\(\s*["']?https?://|(fetch|import)\s*\(?\s*["']https?://|from\s+["']https?://`)
	if external.MatchString(body) {
		t.Fatal("index.html references an external URL")
	}
	for path, ctype := range map[string]string{
		"/css/app.css": "text/css", "/js/main.js": "javascript", "/js/ask.js": "javascript",
		"/fonts/Inter-Variable.woff2": "font/woff2", "/fonts/JetBrainsMono-Variable.woff2": "font/woff2",
		"/suggestions.json": "application/json",
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		if rec.Code != 200 || !strings.Contains(rec.Header().Get("Content-Type"), ctype) {
			t.Errorf("%s: %d %q", path, rec.Code, rec.Header().Get("Content-Type"))
		}
		if external.MatchString(rec.Body.String()) {
			t.Errorf("%s references an external URL", path)
		}
	}
	if rec := httptest.NewRecorder(); true {
		h.ServeHTTP(rec, httptest.NewRequest("GET", "/DESIGN.md", nil))
		if rec.Code == 200 {
			t.Error("DESIGN.md should not be served")
		}
	}
}

type fakeSync struct{ runs int }

func (f *fakeSync) Status(context.Context) any {
	return map[string]any{"configured": true, "reachable": true}
}
func (f *fakeSync) Run(context.Context) (any, error) {
	f.runs++
	return map[string]any{"downloaded": []string{"a.pdf"}}, nil
}

func TestSyncEndpoints(t *testing.T) {
	s := New(fakeAsker{}, Config{})
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/api/sync/status", nil))
	if !strings.Contains(rec.Body.String(), `"configured":false`) {
		t.Fatalf("unconfigured status: %s", rec.Body)
	}
	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/api/sync", nil))
	if rec.Code != 400 {
		t.Fatalf("sync without station: %d", rec.Code)
	}
	fs := &fakeSync{}
	s.Sync = fs
	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/api/sync", nil))
	if rec.Code != 200 || fs.runs != 1 || !strings.Contains(rec.Body.String(), "a.pdf") {
		t.Fatalf("sync: %d %s", rec.Code, rec.Body)
	}
}

func TestWatchOllamaCachesStatus(t *testing.T) {
	down := httptest.NewServer(http.NotFoundHandler())
	down.Close() // nothing listens here any more
	s := New(fakeAsker{}, Config{OllamaURL: down.URL, ChatModel: "qwen3:8b", EmbedModel: "e"})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s.WatchOllama(ctx, time.Hour)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/api/health", nil))
	if !strings.Contains(rec.Body.String(), `"reachable":false`) || !strings.Contains(rec.Body.String(), "ollama serve") {
		t.Fatalf("health while Ollama is down: %s", rec.Body)
	}
}
