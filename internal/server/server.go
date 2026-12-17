// Package server exposes the answer engine over HTTP and serves the
// embedded single-page UI.
package server

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/pritam-ago/nunatak/internal/answer"
	"github.com/pritam-ago/nunatak/internal/ollama"
	"github.com/pritam-ago/nunatak/web"
)

// MaxQuestionLen bounds the question size in characters.
const MaxQuestionLen = 1000

// Asker answers a question; *answer.Engine implements it.
type Asker interface {
	Ask(ctx context.Context, question string) (answer.Response, error)
}

// Config describes the running instance for /api/health.
type Config struct {
	OllamaURL  string
	ChatModel  string
	EmbedModel string
	// Stats reports the live chunk count and document names.
	Stats func() (chunks int, docs []string)
	Gate  answer.Gate
}

// Server holds the handlers' dependencies.
type Server struct {
	Engine Asker
	Cfg    Config
	// Status checks Ollama; replaceable in tests.
	Status func(r *http.Request) ollama.Status
	// Sync, if set, backs the sync panel and the "Sync now" button.
	Sync SyncService
}

// SyncService syncs the library from a base station.
type SyncService interface {
	Status(ctx context.Context) any
	Run(ctx context.Context) (any, error)
}

// New returns a server that checks the real Ollama for health.
func New(engine Asker, cfg Config) *Server {
	return &Server{
		Engine: engine,
		Cfg:    cfg,
		Status: func(r *http.Request) ollama.Status { return ollama.Check(r.Context(), cfg.OllamaURL) },
	}
}

// Handler returns the HTTP routes.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/ask", s.handleAsk)
	mux.HandleFunc("GET /api/health", s.handleHealth)
	mux.HandleFunc("GET /api/sync/status", s.handleSyncStatus)
	mux.HandleFunc("POST /api/sync", s.handleSync)
	mux.Handle("GET /", http.FileServerFS(web.FS))
	return logRequests(mux)
}

type askRequest struct {
	Question string `json:"question"`
}

func (s *Server) handleAsk(w http.ResponseWriter, r *http.Request) {
	var req askRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10))
	if err := dec.Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, `body must be JSON like {"question": "..."}`)
		return
	}
	q := strings.TrimSpace(req.Question)
	if q == "" {
		writeError(w, http.StatusBadRequest, "question is empty")
		return
	}
	if len([]rune(q)) > MaxQuestionLen {
		writeError(w, http.StatusBadRequest, "question is too long (max 1000 characters)")
		return
	}
	resp, err := s.Engine.Ask(r.Context(), q)
	if err != nil {
		log.Printf("ask failed: %v", err)
		status := http.StatusInternalServerError
		var oe *ollama.Error
		if errors.As(err, &oe) {
			status = http.StatusServiceUnavailable
		}
		writeError(w, status, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

type healthResponse struct {
	OK          bool            `json:"ok"`
	Offline     bool            `json:"offline"`
	ChatModel   string          `json:"chat_model"`
	EmbedModel  string          `json:"embed_model"`
	Ollama      ollama.Status   `json:"ollama"`
	ModelsReady map[string]bool `json:"models_ready"`
	Chunks      int             `json:"chunks"`
	Documents   []string        `json:"documents"`
	Gate        answer.Gate     `json:"gate"`
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	st := s.Status(r)
	ready := map[string]bool{"chat": st.Has(s.Cfg.ChatModel), "embed": st.Has(s.Cfg.EmbedModel)}
	chunks, docs := 0, []string(nil)
	if s.Cfg.Stats != nil {
		chunks, docs = s.Cfg.Stats()
	}
	if docs == nil {
		docs = []string{}
	}
	writeJSON(w, http.StatusOK, healthResponse{
		OK:          st.Reachable && ready["chat"] && ready["embed"] && chunks > 0,
		Offline:     true,
		ChatModel:   s.Cfg.ChatModel,
		EmbedModel:  s.Cfg.EmbedModel,
		Ollama:      st,
		ModelsReady: ready,
		Chunks:      chunks,
		Documents:   docs,
		Gate:        s.Cfg.Gate,
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		next.ServeHTTP(w, r)
		if strings.HasPrefix(r.URL.Path, "/api/") {
			log.Printf("%s %s %s", r.Method, r.URL.Path, time.Since(start).Round(time.Millisecond))
		}
	})
}

func (s *Server) handleSyncStatus(w http.ResponseWriter, r *http.Request) {
	if s.Sync == nil {
		writeJSON(w, http.StatusOK, map[string]any{"configured": false})
		return
	}
	writeJSON(w, http.StatusOK, s.Sync.Status(r.Context()))
}

func (s *Server) handleSync(w http.ResponseWriter, r *http.Request) {
	if s.Sync == nil {
		writeError(w, http.StatusBadRequest, "no station configured: start serve with --station http://<host>:9000")
		return
	}
	res, err := s.Sync.Run(r.Context())
	if err != nil {
		log.Printf("sync failed: %v", err)
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}
