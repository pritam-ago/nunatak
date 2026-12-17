package index

import (
	"context"
	"fmt"
)

// Query is one retrieval request.
type Query struct {
	Text string
	// Rewrites are extra phrasings of Text (query expansion). Each one is
	// retrieved separately and every list is fused with RRF.
	Rewrites []string
	K        int
	// Filter, if set, restricts retrieval to chunks it accepts.
	Filter func(Chunk) bool
}

// Retriever returns the chunks most relevant to a question.
type Retriever interface {
	Retrieve(ctx context.Context, q Query) (Retrieval, error)
}

// QueryEmbedder turns a question into a normalised vector.
type QueryEmbedder interface {
	EmbedQuery(ctx context.Context, q string) ([]float32, error)
}

// Hybrid runs vector search and BM25 for each phrasing of the question,
// then fuses all ranked lists with Reciprocal Rank Fusion.
type Hybrid struct {
	Index      *Index
	Embedder   QueryEmbedder
	Candidates int  // per-list length fed into RRF
	RRFK       int  // RRF constant
	UseBM25    bool // false = vectors only (ablation baseline)
	// AgreeDepth is how deep in the BM25 list the top vector chunk must
	// appear for the two methods to "agree".
	AgreeDepth int
}

// NewHybrid builds a hybrid retriever over idx.
func NewHybrid(idx *Index, emb QueryEmbedder) *Hybrid {
	return &Hybrid{
		Index:      idx,
		Embedder:   emb,
		Candidates: 20,
		RRFK:       DefaultRRFK,
		UseBM25:    true,
		AgreeDepth: 10,
	}
}

// Retrieve implements Retriever.
func (h *Hybrid) Retrieve(ctx context.Context, q Query) (Retrieval, error) {
	// Embed outside the lock: it is the slow part and touches no index state.
	phrasings := append([]string{q.Text}, q.Rewrites...)
	qvs := make([][]float32, len(phrasings))
	for i, p := range phrasings {
		v, err := h.Embedder.EmbedQuery(ctx, p)
		if err != nil {
			return Retrieval{}, fmt.Errorf("embed question: %w", err)
		}
		qvs[i] = v
	}

	idx := h.Index
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	if idx.live == 0 {
		return Retrieval{}, nil
	}
	k := q.K
	if k <= 0 {
		k = 5
	}

	var lists [][]Hit
	var sig Signals
	bmScore := map[int]float64{}
	for i, p := range phrasings {
		vecHits := idx.searchVectors(qvs[i], h.Candidates, q.Filter)
		lists = append(lists, vecHits)
		var bmHits []Hit
		var nTerms int
		if h.UseBM25 {
			bmHits, nTerms = idx.bm25.SearchFiltered(p, h.Candidates, idx.Synonyms, func(j int) bool {
				return !idx.Chunks[j].Deleted && (q.Filter == nil || q.Filter(idx.Chunks[j]))
			})
			lists = append(lists, bmHits)
			for _, b := range bmHits {
				if b.Score > bmScore[b.Index] {
					bmScore[b.Index] = b.Score
				}
			}
		}
		s := signalsFor(vecHits, bmHits, nTerms, h.AgreeDepth)
		sig = sig.merge(s, i == 0)
	}

	fused := keepLeaders(RRF(h.RRFK, lists...), lists, k)
	out := Retrieval{Signals: sig, TopCosine: sig.TopCosine, Results: make([]Result, len(fused))}
	for i, f := range fused {
		best := -1.0
		for _, qv := range qvs {
			best = max(best, idx.similarity(f.Index, qv))
		}
		vr, br := ranksFor(f, len(phrasings), h.UseBM25)
		out.Results[i] = Result{
			Chunk:    idx.Chunks[f.Index],
			Cosine:   best,
			BM25:     bmScore[f.Index],
			RRF:      f.Score,
			VecRank:  vr,
			BM25Rank: br,
		}
	}
	return out, nil
}

// keepLeaders returns the top k fused hits, but guarantees that the #1 hit
// of every input list is included. RRF rewards chunks that appear in both
// lists, so a chunk that is the clear winner of one method but missing from
// the other (e.g. BM25 #1 for an exact term the embedding misses) can fall
// below chunks that are mediocre in both. The result stays in fused order.
func keepLeaders(fused []Fused, lists [][]Hit, k int) []Fused {
	if len(fused) <= k {
		return fused
	}
	leader := map[int]bool{}
	for _, l := range lists {
		if len(l) > 0 {
			leader[l[0].Index] = true
		}
	}
	keep := make([]bool, len(fused))
	n := 0
	for i, f := range fused {
		if leader[f.Index] && n < k {
			keep[i] = true
			n++
		}
	}
	for i := range fused {
		if n == k {
			break
		}
		if !keep[i] {
			keep[i] = true
			n++
		}
	}
	out := make([]Fused, 0, k)
	for i, f := range fused {
		if keep[i] {
			out = append(out, f)
		}
	}
	return out
}

// ranksFor reports the best rank of a fused hit among the vector lists and
// among the BM25 lists. Lists alternate vector, BM25 per phrasing when BM25
// is on.
func ranksFor(f Fused, phrasings int, bm25 bool) (vec, bm int) {
	step := 1
	if bm25 {
		step = 2
	}
	for p := 0; p < phrasings; p++ {
		if r := f.Ranks[p*step]; r > 0 && (vec == 0 || r < vec) {
			vec = r
		}
		if bm25 {
			if r := f.Ranks[p*step+1]; r > 0 && (bm == 0 || r < bm) {
				bm = r
			}
		}
	}
	return vec, bm
}

// Signals are the evidence the gate decides on.
type Signals struct {
	// TopCosine is the best cosine similarity in the (filtered) library.
	TopCosine float64 `json:"top_cosine"`
	// BM25Norm is the best BM25 score divided by the number of query terms,
	// so long and short questions are comparable.
	BM25Norm float64 `json:"bm25_norm"`
	// Agree is true when the top vector chunk is also in the BM25 top
	// AgreeDepth: both methods point at the same passage.
	Agree bool `json:"agree"`
}

func signalsFor(vec, bm []Hit, nTerms, depth int) Signals {
	var s Signals
	if len(vec) > 0 {
		s.TopCosine = vec[0].Score
	}
	if len(bm) > 0 && nTerms > 0 {
		s.BM25Norm = bm[0].Score / float64(nTerms)
	}
	if len(vec) > 0 {
		for i, b := range bm {
			if i >= depth {
				break
			}
			if b.Index == vec[0].Index {
				s.Agree = true
				break
			}
		}
	}
	return s
}

// merge keeps the strongest evidence across phrasings.
func (s Signals) merge(o Signals, first bool) Signals {
	if first {
		return o
	}
	return Signals{
		TopCosine: max(s.TopCosine, o.TopCosine),
		BM25Norm:  max(s.BM25Norm, o.BM25Norm),
		Agree:     s.Agree || o.Agree,
	}
}
