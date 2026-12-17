package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pritam-ago/nunatak/internal/answer"
	"github.com/pritam-ago/nunatak/internal/index"
	"github.com/pritam-ago/nunatak/internal/ingest"
	"github.com/pritam-ago/nunatak/internal/library"
)

// --- station ---

func runStation(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("station", flag.ExitOnError)
	lib := fs.String("library", "station-library", "folder of PDFs to serve")
	port := fs.Int("port", 9000, "HTTP port")
	host := fs.String("host", "0.0.0.0", "interface to listen on (0.0.0.0 = the whole LAN)")
	if _, err := parse(fs, args); err != nil {
		return err
	}
	tree, err := library.BuildTree(*lib)
	if err != nil {
		return err
	}
	addr := net.JoinHostPort(*host, strconv.Itoa(*port))
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("cannot listen on %s (try --port %d): %w", addr, *port+1, err)
	}
	hs := &http.Server{Handler: library.StationHandler(*lib), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		hs.Close()
	}()
	log.Printf("station: serving %d files from %s on %s (root %s…)", len(tree.Leaves), *lib, addr, tree.Root()[:12])
	log.Printf("station: on the field laptop run  nunatak sync --from http://<this-host>:%d", *port)
	if err := hs.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// --- sync ---

// syncState is persisted in data/sync.json.
type syncState struct {
	Station    string          `json:"station"`
	LastSync   time.Time       `json:"last_sync"`
	LastResult *library.Result `json:"last_result,omitempty"`
	Reindexed  []string        `json:"reindexed,omitempty"`
}

// syncer pulls changed files from a station and re-indexes only those
// documents. serve and the sync command share it.
type syncer struct {
	cfg     *config
	idx     *index.Index
	station string
	safety  *answer.SafetyConfig // reloaded if manifest.json changes; may be nil

	mu      sync.Mutex // one sync at a time
	running atomic.Bool
}

func (s *syncer) statePath() string { return filepath.Join(filepath.Dir(s.cfg.IndexPath), "sync.json") }

func (s *syncer) loadState() syncState {
	var st syncState
	if b, err := os.ReadFile(s.statePath()); err == nil {
		_ = json.Unmarshal(b, &st)
	}
	return st
}

func (s *syncer) client() *library.Client {
	return &library.Client{Station: s.station, Dir: s.cfg.Library, Logf: log.Printf}
}

// syncReport is what Run returns (and what POST /api/sync sends back).
type syncReport struct {
	library.Result
	Reindexed []string `json:"reindexed"`
	Chunks    int      `json:"chunks"`
	Documents int      `json:"documents"`
}

// Run syncs from the station and re-indexes the changed documents.
func (s *syncer) Run(ctx context.Context) (any, error) {
	if s.station == "" {
		return nil, library.ErrNoStation
	}
	if !s.mu.TryLock() {
		return nil, errors.New("a sync is already running")
	}
	defer s.mu.Unlock()
	s.running.Store(true)
	defer s.running.Store(false)

	res, err := s.client().Sync(ctx)
	if err != nil {
		return nil, err
	}
	rep := syncReport{Result: res, Reindexed: []string{}}
	if len(res.Downloaded) > 0 {
		opt := ingest.DefaultOptions()
		opt.Lang = s.idx.Lang
		done, err := ingest.Reindex(ctx, s.idx, s.cfg.Library, res.Downloaded, opt, s.cfg.embedder())
		rep.Reindexed = done
		if err != nil {
			return rep, err
		}
		if err := s.persist(); err != nil {
			return rep, err
		}
		for _, f := range res.Downloaded {
			if f == library.ManifestFile && s.safety != nil {
				if cfg, err := loadSafety(s.cfg.Library); err == nil {
					s.safety.Set(cfg.Docs)
					log.Printf("sync: manifest updated, %d safety documents", len(cfg.Docs))
				}
			}
		}
	}
	rep.Chunks, rep.Documents = s.idx.Len(), len(s.idx.Docs())
	st := syncState{Station: s.station, LastSync: res.When, LastResult: &res, Reindexed: rep.Reindexed}
	if b, err := json.MarshalIndent(st, "", "  "); err == nil {
		_ = os.WriteFile(s.statePath(), b, 0o644)
	}
	return rep, nil
}

// persist saves the index and vector graph, compacting first if more than
// a third of the chunks are tombstones.
func (s *syncer) persist() error {
	if t := s.idx.Tombstones(); t > 0 && t*3 > len(s.idx.Chunks) {
		log.Printf("sync: compacting index (%d tombstones)", t)
		s.idx.Compact()
		if err := s.idx.Save(s.cfg.IndexPath); err != nil {
			return err
		}
		return buildVectorIndex(s.idx, s.cfg.VectorIndex, s.cfg.IndexPath)
	}
	if err := s.idx.Save(s.cfg.IndexPath); err != nil {
		return err
	}
	return saveVectorIndex(s.idx, s.cfg.IndexPath)
}

// syncStatus is GET /api/sync/status.
type syncStatus struct {
	Configured bool       `json:"configured"`
	Station    string     `json:"station,omitempty"`
	Reachable  bool       `json:"reachable"`
	Error      string     `json:"error,omitempty"`
	Running    bool       `json:"running"`
	LastSync   *time.Time `json:"last_sync,omitempty"`
	Documents  int        `json:"documents"`
	Chunks     int        `json:"chunks"`
	Remote     int        `json:"remote_files,omitempty"`
}

// Status reports the station's reachability and the last sync.
func (s *syncer) Status(ctx context.Context) any {
	st := syncStatus{Configured: s.station != "", Station: s.station, Running: s.running.Load(),
		Documents: len(s.idx.Docs()), Chunks: s.idx.Len()}
	if last := s.loadState(); !last.LastSync.IsZero() {
		st.LastSync = &last.LastSync
	}
	if s.station != "" {
		ri, err := s.client().Ping(ctx)
		st.Reachable = err == nil
		st.Remote = ri.Leaves
		if err != nil {
			st.Error = "station not reachable"
		}
	}
	return st
}

func runSync(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("sync", flag.ExitOnError)
	c := commonFlags(fs)
	from := fs.String("from", "", "station URL, e.g. http://192.168.1.10:9000")
	if _, err := parse(fs, args); err != nil {
		return err
	}
	if *from == "" {
		return errors.New("usage: nunatak sync --from http://<station-host>:9000")
	}
	if !strings.HasPrefix(*from, "http://") && !strings.HasPrefix(*from, "https://") {
		*from = "http://" + *from
	}
	idx, err := c.loadIndex()
	if err != nil {
		return err
	}
	s := &syncer{cfg: c, idx: idx, station: *from}
	out, err := s.Run(ctx)
	if err != nil {
		return err
	}
	rep := out.(syncReport)
	switch {
	case rep.InSync:
		fmt.Printf("Already in sync with %s (root %s…)\n", rep.Station, rep.RemoteRoot[:12])
	case len(rep.Downloaded) == 0:
		fmt.Printf("Nothing new on %s\n", rep.Station)
	default:
		fmt.Printf("Downloaded %d file(s), %d bytes: %s\n", len(rep.Downloaded), rep.Bytes, strings.Join(rep.Downloaded, ", "))
		fmt.Printf("Re-indexed: %s\n", strings.Join(rep.Reindexed, ", "))
	}
	if len(rep.Resumed) > 0 {
		fmt.Printf("Resumed partial downloads: %s\n", strings.Join(rep.Resumed, ", "))
	}
	if len(rep.LocalOnly) > 0 {
		fmt.Printf("Kept local-only files: %s\n", strings.Join(rep.LocalOnly, ", "))
	}
	fmt.Printf("Library: %d documents, %d chunks (%d tree requests)\n", rep.Documents, rep.Chunks, rep.Requests)
	return nil
}
