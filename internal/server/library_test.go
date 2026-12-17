package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pritam-ago/nunatak/internal/answer"
	"github.com/pritam-ago/nunatak/internal/index"
	"github.com/pritam-ago/nunatak/internal/libview"
	"github.com/pritam-ago/nunatak/internal/stats"
)

type vecEmb struct{}

func (vecEmb) EmbedQuery(context.Context, string) ([]float32, error) { return []float32{1, 0}, nil }

// libServer builds a server over a temporary library with one document and
// a secret file next to (outside) the library folder.
func libServer(t *testing.T) (*Server, string) {
	t.Helper()
	dir := t.TempDir()
	lib := filepath.Join(dir, "library")
	os.MkdirAll(lib, 0o755)
	os.WriteFile(filepath.Join(lib, "alpha.pdf"), []byte("%PDF-1.4 alpha"), 0o644)
	os.WriteFile(filepath.Join(dir, "secret.pdf"), []byte("%PDF-1.4 SECRET"), 0o644)
	os.WriteFile(filepath.Join(lib, "manifest.json"), []byte(`{"documents":{"alpha":{"title":"Alpha Treaty","tags":["treaty"]}}}`), 0o644)
	idx, err := index.New("fake", []index.Chunk{
		{ChunkID: "alpha#p1#c1", Doc: "alpha", Page: 1, Text: "Antarctica shall be used for peaceful purposes only."},
	}, [][]float32{{1, 0}})
	if err != nil {
		t.Fatal(err)
	}
	v := &libview.View{Index: idx, LibDir: lib, IndexPath: filepath.Join(dir, "index.json"),
		Retriever: index.NewHybrid(idx, vecEmb{}), Gate: answer.DefaultGate}
	s := New(fakeAsker{}, Config{})
	s.Library = v
	s.Stats = stats.Open(filepath.Join(dir, "data", "stats.json"))
	evalPath := filepath.Join(dir, "results.json")
	os.WriteFile(evalPath, []byte(`{"summary":{"answerable_correct":18}}`), 0o644)
	s.EvalPath = evalPath
	return s, dir
}

func get(t *testing.T, h http.Handler, method, path string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(method, path, nil))
	return rec
}

func TestLibraryFileServesPDF(t *testing.T) {
	s, _ := libServer(t)
	rec := get(t, s.Handler(), "GET", "/api/library/alpha/file")
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "application/pdf" || rec.Body.String() != "%PDF-1.4 alpha" {
		t.Fatalf("file: %d %q %q", rec.Code, rec.Header().Get("Content-Type"), rec.Body.String())
	}
}

func TestLibraryFileRejectsPathTraversal(t *testing.T) {
	s, _ := libServer(t)
	h := s.Handler()
	for _, p := range []string{
		"/api/library/..%2Fsecret/file",
		"/api/library/..%5Csecret/file",
		"/api/library/%2E%2E%2Fsecret/file",
		"/api/library/../secret/file",
		"/api/library/secret/file",
		"/api/library/manifest/file",
		"/api/library/alpha%2F..%2F..%2Fsecret/file",
	} {
		rec := get(t, h, "GET", p)
		if rec.Code == 200 || strings.Contains(rec.Body.String(), "SECRET") {
			t.Errorf("%s: served (%d %q)", p, rec.Code, rec.Body.String())
		}
	}
}

func TestLibraryListPagesSearch(t *testing.T) {
	s, _ := libServer(t)
	h := s.Handler()
	rec := get(t, h, "GET", "/api/library")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"title":"Alpha Treaty"`) {
		t.Fatalf("library: %d %s", rec.Code, rec.Body)
	}
	rec = get(t, h, "GET", "/api/library/alpha/pages")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"chunk_id":"alpha#p1#c1"`) {
		t.Fatalf("pages: %d %s", rec.Code, rec.Body)
	}
	if rec := get(t, h, "GET", "/api/library/nope/pages"); rec.Code != 404 {
		t.Fatalf("unknown pages: %d", rec.Code)
	}
	rec = get(t, h, "GET", "/api/search?q=peaceful+purposes")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"doc_title":"Alpha Treaty"`) {
		t.Fatalf("search: %d %s", rec.Code, rec.Body)
	}
	if rec := get(t, h, "GET", "/api/search?q="); rec.Code != 400 {
		t.Fatalf("empty search: %d", rec.Code)
	}
}

type citingAsker struct{}

func (citingAsker) Ask(_ context.Context, q string) (answer.Response, error) {
	return answer.Response{Question: q, Answer: "Peace [S1].", TopScore: 0.81, LatencyMS: 1200,
		Citations: []answer.Citation{{Tag: "S1", Doc: "alpha", Page: 1, Text: "x"}},
		Stages:    []answer.Stage{{Name: "search", MS: 12, Status: "ok"}, {Name: "llm", MS: 1180, Status: "ok"}}}, nil
}

func TestAskEnrichesTitlesAndRecordsStatsWithoutText(t *testing.T) {
	s, dir := libServer(t)
	s.Engine = citingAsker{}
	h := s.Handler()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/api/ask", strings.NewReader(`{"question":"secret phrase about peace?"}`)))
	if !strings.Contains(rec.Body.String(), `"doc_title":"Alpha Treaty"`) {
		t.Fatalf("no doc_title: %s", rec.Body)
	}
	rec = get(t, h, "GET", "/api/stats")
	var st struct {
		Library libview.Stats `json:"library"`
		Usage   stats.Usage   `json:"usage"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	if st.Usage.Questions != 1 || st.Usage.Answered != 1 || st.Library.Documents != 1 || st.Usage.TopDocs[0].Doc != "alpha" {
		t.Fatalf("stats: %+v", st)
	}
	if err := s.Stats.Flush(); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, "data", "stats.json"))
	if strings.Contains(string(b), "secret phrase") || strings.Contains(rec.Body.String(), "secret phrase") {
		t.Fatal("question text was stored or exposed in stats")
	}
	if rec := get(t, h, "DELETE", "/api/stats"); rec.Code != 200 || s.Stats.Snapshot().Questions != 0 {
		t.Fatalf("reset: %d", rec.Code)
	}
	if rec := get(t, h, "GET", "/api/eval/latest"); rec.Code != 200 || !strings.Contains(rec.Body.String(), "answerable_correct") {
		t.Fatalf("eval latest: %d %s", rec.Code, rec.Body)
	}
}
