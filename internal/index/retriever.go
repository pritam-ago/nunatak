package index

import (
	"context"
	"fmt"
)

// Retriever returns the chunks most relevant to a question.
type Retriever interface {
	Retrieve(ctx context.Context, query string, k int) (Retrieval, error)
}

// QueryEmbedder turns a question into a normalised vector.
type QueryEmbedder interface {
	EmbedQuery(ctx context.Context, q string) ([]float32, error)
}

// Hybrid runs vector search and BM25, then fuses the two ranked lists with
// Reciprocal Rank Fusion.
type Hybrid struct {
	Chunks     []Chunk
	Vec        VectorSearcher
	BM25       *BM25
	Embedder   QueryEmbedder
	Candidates int // per-method list length fed into RRF
	RRFK       int
}

// NewHybrid builds a hybrid retriever over idx using brute-force vectors.
func NewHybrid(idx *Index, emb QueryEmbedder) *Hybrid {
	return &Hybrid{
		Chunks:     idx.Chunks,
		Vec:        &BruteForce{Vectors: idx.Vectors},
		BM25:       idx.BM25Index(),
		Embedder:   emb,
		Candidates: 20,
		RRFK:       DefaultRRFK,
	}
}

// Retrieve implements Retriever.
func (h *Hybrid) Retrieve(ctx context.Context, query string, k int) (Retrieval, error) {
	if len(h.Chunks) == 0 {
		return Retrieval{}, nil
	}
	qv, err := h.Embedder.EmbedQuery(ctx, query)
	if err != nil {
		return Retrieval{}, fmt.Errorf("embed question: %w", err)
	}
	vecHits := h.Vec.Search(qv, h.Candidates)
	bmHits := h.BM25.Search(query, h.Candidates)

	var top float64
	if len(vecHits) > 0 {
		top = vecHits[0].Score
	}
	bmScore := map[int]float64{}
	for _, b := range bmHits {
		bmScore[b.Index] = b.Score
	}

	fused := RRF(h.RRFK, vecHits, bmHits)
	if len(fused) > k {
		fused = fused[:k]
	}
	out := Retrieval{TopCosine: top, Results: make([]Result, len(fused))}
	for i, f := range fused {
		out.Results[i] = Result{
			Chunk:    h.Chunks[f.Index],
			Cosine:   h.Vec.Similarity(f.Index, qv),
			BM25:     bmScore[f.Index],
			RRF:      f.Score,
			VecRank:  f.Ranks[0],
			BM25Rank: f.Ranks[1],
		}
	}
	return out, nil
}
