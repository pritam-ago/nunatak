package server

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/pritam-ago/nunatak/internal/answer"
	"github.com/pritam-ago/nunatak/internal/libview"
	"github.com/pritam-ago/nunatak/internal/stats"
)

// LibraryService browses the indexed library; *libview.View implements it.
type LibraryService interface {
	Documents() ([]libview.Doc, error)
	Pages(id string) (libview.DocPages, error)
	FilePath(id string) (string, error)
	Search(ctx context.Context, q string, k int) (libview.SearchResult, error)
	LibraryStats() (libview.Stats, error)
	Titles() map[string]string
}

func (s *Server) libraryRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/library", s.handleLibrary)
	mux.HandleFunc("GET /api/library/{id}/file", s.handleLibraryFile)
	mux.HandleFunc("GET /api/library/{id}/pages", s.handleLibraryPages)
	mux.HandleFunc("GET /api/search", s.handleSearch)
	mux.HandleFunc("GET /api/stats", s.handleStats)
	mux.HandleFunc("DELETE /api/stats", s.handleStatsReset)
	mux.HandleFunc("GET /api/eval/latest", s.handleEvalLatest)
}

func (s *Server) needLibrary(w http.ResponseWriter) bool {
	if s.Library == nil {
		writeError(w, http.StatusNotFound, "library browsing is not available")
		return false
	}
	return true
}

func (s *Server) handleLibrary(w http.ResponseWriter, r *http.Request) {
	if !s.needLibrary(w) {
		return
	}
	docs, err := s.Library.Documents()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"documents": docs})
}

// handleLibraryFile serves a document's PDF. Only indexed documents in the
// library folder are served; the id is validated by the library service
// (no path separators, no "..").
func (s *Server) handleLibraryFile(w http.ResponseWriter, r *http.Request) {
	if !s.needLibrary(w) {
		return
	}
	path, err := s.Library.FilePath(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, "no such document")
		return
	}
	f, err := os.Open(path)
	if err != nil {
		writeError(w, http.StatusNotFound, "no such document")
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", `inline; filename="`+filepath.Base(path)+`"`)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, filepath.Base(path), st.ModTime(), f)
}

func (s *Server) handleLibraryPages(w http.ResponseWriter, r *http.Request) {
	if !s.needLibrary(w) {
		return
	}
	dp, err := s.Library.Pages(r.PathValue("id"))
	if errors.Is(err, libview.ErrNotFound) {
		writeError(w, http.StatusNotFound, "no such document")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, dp)
}

func (s *Server) handleSearch(w http.ResponseWriter, r *http.Request) {
	if !s.needLibrary(w) {
		return
	}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" {
		writeError(w, http.StatusBadRequest, "q is empty")
		return
	}
	if len([]rune(q)) > MaxQuestionLen {
		writeError(w, http.StatusBadRequest, "query is too long")
		return
	}
	k, _ := strconv.Atoi(r.URL.Query().Get("k"))
	res, err := s.Library.Search(r.Context(), q, k)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleStats(w http.ResponseWriter, r *http.Request) {
	out := map[string]any{}
	if s.Library != nil {
		if ls, err := s.Library.LibraryStats(); err == nil {
			out["library"] = ls
		}
	}
	if s.Stats != nil {
		out["usage"] = s.Stats.Snapshot()
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleStatsReset(w http.ResponseWriter, r *http.Request) {
	if s.Stats == nil {
		writeError(w, http.StatusNotFound, "stats are not enabled")
		return
	}
	s.Stats.Reset()
	if err := s.Stats.Flush(); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"reset": true})
}

// handleEvalLatest returns the JSON written by the last `nunatak eval`.
func (s *Server) handleEvalLatest(w http.ResponseWriter, r *http.Request) {
	if s.EvalPath == "" {
		writeError(w, http.StatusNotFound, "no eval results configured")
		return
	}
	b, err := os.ReadFile(s.EvalPath)
	if err != nil {
		writeError(w, http.StatusNotFound, "no eval results yet: run `nunatak eval --ablation`")
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Write(b)
}

// enrich fills readable document titles into a response.
func (s *Server) enrich(resp *answer.Response) {
	if s.Library == nil {
		return
	}
	titles := s.Library.Titles()
	set := func(c *answer.Citation) {
		if t := titles[c.Doc]; t != "" {
			c.DocTitle = t
		} else if c.DocTitle == "" {
			c.DocTitle = c.Doc
		}
	}
	for i := range resp.Citations {
		set(&resp.Citations[i])
	}
	for i := range resp.Nearest {
		set(&resp.Nearest[i])
	}
	if resp.SafetyPassage != nil {
		set(resp.SafetyPassage)
	}
}

// record adds an anonymous stats record: no question text.
func (s *Server) record(resp answer.Response) {
	if s.Stats == nil {
		return
	}
	rec := stats.Record{
		Time:     time.Now().UTC(),
		Outcome:  map[bool]string{true: "refused", false: "answered"}[resp.Refused],
		Reason:   resp.RefusalReason,
		Safety:   resp.Safety,
		Expanded: len(resp.Rewrites) > 0,
		Score:    resp.TopScore,
		Stages:   map[string]float64{},
		TotalMS:  float64(resp.LatencyMS),
	}
	for _, st := range resp.Stages {
		if st.Status != "skipped" {
			rec.Stages[st.Name] = st.MS
		}
	}
	for _, c := range resp.Citations {
		rec.Cited = append(rec.Cited, stats.Ref{Doc: c.Doc, Page: c.Page})
	}
	s.Stats.Add(rec)
}
