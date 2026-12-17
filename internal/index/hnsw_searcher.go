package index

import (
	"fmt"
	"log"
	"os"
	"time"

	"github.com/pritam-ago/nunatak/internal/index/hnsw"
)

// HNSW adapts the hand-written HNSW graph to VectorSearcher.
type HNSW struct {
	G *hnsw.Graph
}

// accessor reads vectors from the index (the slice may grow, so read it
// through the pointer every time).
func accessor(idx *Index) func(int) []float32 {
	return func(id int) []float32 { return idx.Vectors[id] }
}

// BuildHNSW builds a graph over the live chunks of idx.
func BuildHNSW(idx *Index, cfg hnsw.Config) *HNSW {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	g := hnsw.New(cfg, accessor(idx))
	for i, c := range idx.Chunks {
		if !c.Deleted {
			_ = g.Insert(i) // ids are unique by construction
		}
	}
	return &HNSW{G: g}
}

// Search implements VectorSearcher.
func (h *HNSW) Search(q []float32, k int) []Hit {
	res := h.G.Search(q, k)
	out := make([]Hit, len(res))
	for i, r := range res {
		out[i] = Hit{Index: r.ID, Score: r.Similarity}
	}
	return out
}

// Insert implements VectorSearcher.
func (h *HNSW) Insert(i int) {
	if err := h.G.Insert(i); err != nil {
		log.Printf("hnsw: %v", err)
	}
}

// Delete implements VectorSearcher.
func (h *HNSW) Delete(i int) { h.G.Delete(i) }

// Name implements VectorSearcher.
func (h *HNSW) Name() string { return "hnsw" }

// stamp ties a saved graph to one state of the index.
func stamp(idx *Index) string {
	return fmt.Sprintf("%d|%s", len(idx.Chunks), idx.UpdatedAt.UTC().Format(time.RFC3339Nano))
}

// SaveHNSW writes the graph next to the index.
func SaveHNSW(path string, idx *Index, h *HNSW) error {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	return writeAtomic(path, func(f *os.File) error { return h.G.Save(f, stamp(idx)) })
}

// LoadHNSW reads a saved graph if it matches the index. ok is false (with
// no error) when the file is missing or stale, so the caller rebuilds.
func LoadHNSW(path string, idx *Index, cfg hnsw.Config) (h *HNSW, ok bool, err error) {
	f, err := os.Open(path)
	if os.IsNotExist(err) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	defer f.Close()
	g, meta, err := hnsw.Load(f, accessor(idx))
	if err != nil {
		return nil, false, nil // unreadable: rebuild
	}
	if meta != stamp(idx) {
		return nil, false, nil
	}
	if g.M != cfg.M || g.EfConstruction != cfg.EfConstruction {
		return nil, false, nil // built with other parameters: rebuild
	}
	g.EfSearch = cfg.EfSearch
	return &HNSW{G: g}, true, nil
}
