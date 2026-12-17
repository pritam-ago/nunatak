package index

// VectorSearcher finds the live chunks nearest to a query vector. Vectors
// live in Index.Vectors; a searcher refers to them by chunk position.
// Implementations are called with the index lock held and must not lock it.
type VectorSearcher interface {
	// Search returns the k most similar live chunks, best first, scored by
	// cosine similarity.
	Search(q []float32, k int) []Hit
	// Insert adds chunk i, whose vector is already in Index.Vectors.
	Insert(i int)
	// Delete removes chunk i from results.
	Delete(i int)
	// Name identifies the implementation ("brute" or "hnsw").
	Name() string
}

// BruteForce compares the query against every live vector. Vectors must be
// L2-normalised, so cosine similarity is the dot product.
type BruteForce struct {
	idx *Index
}

// NewBruteForce returns a brute-force searcher over idx.
func NewBruteForce(idx *Index) *BruteForce { return &BruteForce{idx: idx} }

// Search implements VectorSearcher.
func (b *BruteForce) Search(q []float32, k int) []Hit {
	hits := make([]Hit, 0, len(b.idx.Vectors))
	for i, v := range b.idx.Vectors {
		if !b.idx.Chunks[i].Deleted {
			hits = append(hits, Hit{Index: i, Score: Dot(v, q)})
		}
	}
	return topK(hits, k)
}

// Insert implements VectorSearcher; brute force reads Index.Vectors directly.
func (b *BruteForce) Insert(int) {}

// Delete implements VectorSearcher; deleted chunks are skipped in Search.
func (b *BruteForce) Delete(int) {}

// Name implements VectorSearcher.
func (b *BruteForce) Name() string { return "brute" }

// Dot is the dot product of two equal-length vectors.
func Dot(a, b []float32) float64 {
	n := min(len(a), len(b))
	var s float64
	for i := 0; i < n; i++ {
		s += float64(a[i]) * float64(b[i])
	}
	return s
}
