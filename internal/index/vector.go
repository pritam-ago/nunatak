package index

// VectorSearcher finds the chunks nearest to a query vector. BruteForce is
// the MVP implementation; a hand-written HNSW index can replace it later
// without touching the hybrid retriever.
type VectorSearcher interface {
	// Search returns the k most similar chunks, best first, scored by cosine.
	Search(q []float32, k int) []Hit
	// Similarity is the cosine similarity between q and chunk i.
	Similarity(i int, q []float32) float64
}

// BruteForce compares the query against every vector. Vectors must be
// L2-normalised, so cosine similarity is the dot product.
type BruteForce struct {
	Vectors [][]float32
}

// Search implements VectorSearcher.
func (b *BruteForce) Search(q []float32, k int) []Hit {
	hits := make([]Hit, len(b.Vectors))
	for i := range b.Vectors {
		hits[i] = Hit{Index: i, Score: b.Similarity(i, q)}
	}
	return topK(hits, k)
}

// Similarity implements VectorSearcher.
func (b *BruteForce) Similarity(i int, q []float32) float64 {
	return Dot(b.Vectors[i], q)
}

// Dot is the dot product of two equal-length vectors.
func Dot(a, b []float32) float64 {
	n := min(len(a), len(b))
	var s float64
	for i := 0; i < n; i++ {
		s += float64(a[i]) * float64(b[i])
	}
	return s
}
