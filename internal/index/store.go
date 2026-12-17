package index

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// FormatVersion is bumped when the on-disk layout changes.
const FormatVersion = 1

// Index is the persisted library: chunks, their vectors (same order) and
// BM25 statistics.
type Index struct {
	Version    int         `json:"version"`
	EmbedModel string      `json:"embed_model"`
	Dim        int         `json:"dim"`
	CreatedAt  time.Time   `json:"created_at"`
	Chunks     []Chunk     `json:"chunks"`
	Vectors    [][]float32 `json:"vectors"`
	BM25       BM25Stats   `json:"bm25"`

	bm25 *BM25
}

// New builds an index from chunks and their normalised vectors.
func New(embedModel string, chunks []Chunk, vectors [][]float32) (*Index, error) {
	if len(chunks) != len(vectors) {
		return nil, fmt.Errorf("index: %d chunks but %d vectors", len(chunks), len(vectors))
	}
	idx := &Index{
		Version:    FormatVersion,
		EmbedModel: embedModel,
		CreatedAt:  time.Now().UTC(),
		Chunks:     chunks,
		Vectors:    vectors,
	}
	if len(vectors) > 0 {
		idx.Dim = len(vectors[0])
	}
	idx.buildBM25()
	idx.BM25 = idx.bm25.Stats
	return idx, nil
}

func (idx *Index) buildBM25() {
	texts := make([]string, len(idx.Chunks))
	for i, c := range idx.Chunks {
		texts[i] = c.Text
	}
	idx.bm25 = NewBM25(texts)
}

// BM25Index returns the in-memory BM25 index.
func (idx *Index) BM25Index() *BM25 { return idx.bm25 }

// Docs returns the distinct document names, in first-seen order.
func (idx *Index) Docs() []string {
	seen := map[string]bool{}
	var out []string
	for _, c := range idx.Chunks {
		if !seen[c.Doc] {
			seen[c.Doc] = true
			out = append(out, c.Doc)
		}
	}
	return out
}

// Save writes the index as JSON, creating the folder and replacing any
// existing file atomically.
func (idx *Index) Save(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "index-*.json.tmp")
	if err != nil {
		return err
	}
	enc := json.NewEncoder(tmp)
	if err := enc.Encode(idx); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// Load reads an index written by Save and rebuilds its in-memory BM25 index.
func Load(path string) (*Index, error) {
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("no index at %s: run `nunatak ingest --library ./library` first", path)
		}
		return nil, err
	}
	defer f.Close()
	var idx Index
	if err := json.NewDecoder(f).Decode(&idx); err != nil {
		return nil, fmt.Errorf("read index %s: %w (re-run ingest)", path, err)
	}
	if idx.Version != FormatVersion {
		return nil, fmt.Errorf("index %s has format v%d, this build reads v%d: re-run ingest", path, idx.Version, FormatVersion)
	}
	if len(idx.Chunks) != len(idx.Vectors) {
		return nil, fmt.Errorf("index %s is inconsistent (%d chunks, %d vectors): re-run ingest", path, len(idx.Chunks), len(idx.Vectors))
	}
	// BM25 term frequencies are cheap to recompute; the persisted stats are
	// kept for inspection and match what is rebuilt here.
	idx.buildBM25()
	return &idx, nil
}
