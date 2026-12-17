// Package index stores the chunk library and provides retrieval over it:
// brute-force vector search, hand-written BM25 and a hybrid retriever that
// fuses both with Reciprocal Rank Fusion.
package index

// Chunk is one retrievable passage of a source document.
type Chunk struct {
	ChunkID string `json:"chunk_id"`
	Doc     string `json:"doc"`  // file name without extension
	Page    int    `json:"page"` // 1-based page number
	Text    string `json:"text"`
	// Deleted marks a chunk removed by an incremental update (a tombstone).
	Deleted bool `json:"deleted,omitempty"`
}

// Hit is a scored position in the chunk list, as returned by one search method.
type Hit struct {
	Index int     // position in Index.Chunks
	Score float64 // method-specific score (cosine or BM25)
}

// Result is one chunk returned by a Retriever after fusion.
type Result struct {
	Chunk    Chunk
	Cosine   float64 // cosine similarity between query and chunk
	BM25     float64 // BM25 score (0 if not in the BM25 candidate list)
	RRF      float64 // fused score
	VecRank  int     // 1-based rank in the vector list, 0 if absent
	BM25Rank int     // 1-based rank in the BM25 list, 0 if absent
}

// Retrieval is the output of a retriever for one query.
type Retrieval struct {
	Results []Result
	Signals Signals
	// TopCosine is the best cosine similarity over the whole library. The
	// evidence gate uses it to decide whether the library can answer at all.
	TopCosine float64
}
