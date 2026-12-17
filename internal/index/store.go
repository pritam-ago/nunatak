package index

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// FormatVersion is bumped when the on-disk layout changes.
const FormatVersion = 2

// Index is the persisted library: chunks, their vectors (same order) and
// BM25 statistics. Removed chunks stay as tombstones (Deleted, no text) so
// chunk positions, and the vector graph that refers to them, stay stable
// until the next Compact.
type Index struct {
	Version    int         `json:"version"`
	EmbedModel string      `json:"embed_model"`
	Dim        int         `json:"dim"`
	CreatedAt  time.Time   `json:"created_at"`
	UpdatedAt  time.Time   `json:"updated_at"`
	Lang       string      `json:"lang,omitempty"` // ingest language filter, reused by sync
	Chunks     []Chunk     `json:"chunks"`
	Vectors    [][]float32 `json:"vectors"`
	BM25       BM25Stats   `json:"bm25"`

	// Synonyms expand BM25 queries; loaded separately, not persisted here.
	Synonyms *Synonyms `json:"-"`

	mu   sync.RWMutex
	bm25 *BM25
	vec  VectorSearcher
	live int // chunks not deleted
}

// New builds an index from chunks and their normalised vectors, with a
// brute-force vector searcher. Call UseVectorSearcher to change it.
func New(embedModel string, chunks []Chunk, vectors [][]float32) (*Index, error) {
	if len(chunks) != len(vectors) {
		return nil, fmt.Errorf("index: %d chunks but %d vectors", len(chunks), len(vectors))
	}
	now := time.Now().UTC()
	idx := &Index{
		Version:    FormatVersion,
		EmbedModel: embedModel,
		CreatedAt:  now,
		UpdatedAt:  now,
		Chunks:     chunks,
		Vectors:    vectors,
	}
	if len(vectors) > 0 {
		idx.Dim = len(vectors[0])
	}
	idx.rebuild()
	idx.vec = &BruteForce{idx: idx}
	return idx, nil
}

// rebuild recomputes BM25 and the live count from the chunks.
func (idx *Index) rebuild() {
	texts := make([]string, len(idx.Chunks))
	idx.live = 0
	for i, c := range idx.Chunks {
		if !c.Deleted {
			texts[i] = c.Text
			idx.live++
		}
	}
	idx.bm25 = NewBM25(texts)
	for i, c := range idx.Chunks {
		if c.Deleted {
			idx.bm25.Remove(i)
		}
	}
	idx.BM25 = idx.bm25.Stats
}

// UseVectorSearcher replaces the vector searcher (e.g. with HNSW).
func (idx *Index) UseVectorSearcher(v VectorSearcher) {
	idx.mu.Lock()
	defer idx.mu.Unlock()
	idx.vec = v
}

// VectorSearcher returns the current vector searcher.
func (idx *Index) VectorSearcher() VectorSearcher {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	return idx.vec
}

// BM25Index returns the in-memory BM25 index.
func (idx *Index) BM25Index() *BM25 { return idx.bm25 }

// Len is the number of live (not deleted) chunks.
func (idx *Index) Len() int {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	return idx.live
}

// Docs returns the distinct live document names, in first-seen order.
func (idx *Index) Docs() []string {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	seen := map[string]bool{}
	out := []string{}
	for _, c := range idx.Chunks {
		if !c.Deleted && !seen[c.Doc] {
			seen[c.Doc] = true
			out = append(out, c.Doc)
		}
	}
	return out
}

// LiveChunks returns a copy of the live chunks with their positions.
func (idx *Index) LiveChunks() (pos []int, chunks []Chunk) {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	for i, c := range idx.Chunks {
		if !c.Deleted {
			pos = append(pos, i)
			chunks = append(chunks, c)
		}
	}
	return pos, chunks
}

// searchVectors returns the top k live chunks for q. With a filter it
// scans the accepted chunks exactly; otherwise it asks the vector searcher.
// Callers hold idx.mu.
func (idx *Index) searchVectors(q []float32, k int, filter func(Chunk) bool) []Hit {
	if filter == nil {
		return idx.vec.Search(q, k)
	}
	var hits []Hit
	for i, c := range idx.Chunks {
		if !c.Deleted && filter(c) {
			hits = append(hits, Hit{Index: i, Score: Dot(idx.Vectors[i], q)})
		}
	}
	return topK(hits, k)
}

func (idx *Index) similarity(i int, q []float32) float64 { return Dot(idx.Vectors[i], q) }

// ReplaceDoc removes every chunk of doc and adds the given chunks in its
// place, updating BM25 and the vector searcher incrementally. Pass no
// chunks to remove a document.
func (idx *Index) ReplaceDoc(doc string, chunks []Chunk, vectors [][]float32) error {
	if len(chunks) != len(vectors) {
		return fmt.Errorf("index: %d chunks but %d vectors", len(chunks), len(vectors))
	}
	idx.mu.Lock()
	defer idx.mu.Unlock()
	for i := range idx.Chunks {
		c := &idx.Chunks[i]
		if c.Doc == doc && !c.Deleted {
			c.Deleted = true
			c.Text = ""
			idx.bm25.Remove(i)
			idx.vec.Delete(i)
			idx.live--
		}
	}
	for j, c := range chunks {
		if idx.Dim != 0 && len(vectors[j]) != idx.Dim {
			return fmt.Errorf("index: vector has %d dims, index has %d", len(vectors[j]), idx.Dim)
		}
		idx.Dim = len(vectors[j])
		i := len(idx.Chunks)
		idx.Chunks = append(idx.Chunks, c)
		idx.Vectors = append(idx.Vectors, vectors[j])
		idx.bm25.Add(c.Text)
		idx.vec.Insert(i)
		idx.live++
	}
	idx.BM25 = idx.bm25.Stats
	idx.UpdatedAt = time.Now().UTC()
	return nil
}

// Tombstones is the number of deleted chunks still held.
func (idx *Index) Tombstones() int {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	return len(idx.Chunks) - idx.live
}

// Compact drops deleted chunks and rebuilds BM25. Chunk positions change,
// so the caller must rebuild the vector searcher afterwards.
func (idx *Index) Compact() {
	idx.mu.Lock()
	defer idx.mu.Unlock()
	var chunks []Chunk
	var vecs [][]float32
	for i, c := range idx.Chunks {
		if !c.Deleted {
			chunks = append(chunks, c)
			vecs = append(vecs, idx.Vectors[i])
		}
	}
	idx.Chunks, idx.Vectors = chunks, vecs
	idx.rebuild()
	idx.vec = &BruteForce{idx: idx}
}

// Save writes the index as JSON, creating the folder and replacing any
// existing file atomically.
func (idx *Index) Save(path string) error {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	return writeAtomic(path, func(f *os.File) error { return json.NewEncoder(f).Encode(idx) })
}

// writeAtomic writes to a temporary file in the same folder, then renames.
func writeAtomic(path string, write func(*os.File) error) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	if err := write(tmp); err != nil {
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

// Load reads an index written by Save, rebuilds BM25 and uses a
// brute-force vector searcher.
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
	idx.rebuild()
	idx.vec = &BruteForce{idx: &idx}
	return &idx, nil
}
