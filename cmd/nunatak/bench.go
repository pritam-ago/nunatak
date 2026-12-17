package main

import (
	"context"
	"flag"
	"fmt"
	"math"
	"math/rand"
	"path/filepath"
	"time"

	"github.com/pritam-ago/nunatak/internal/eval"
	"github.com/pritam-ago/nunatak/internal/index"
	"github.com/pritam-ago/nunatak/internal/index/hnsw"
)

// runBench measures HNSW recall@k against brute force, and query latency.
func runBench(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("bench", flag.ExitOnError)
	c := commonFlags(fs)
	file := fs.String("file", filepath.Join("eval", "questions.json"), "eval questions used as queries")
	nRandom := fs.Int("random", 200, "random chunk texts used as extra queries")
	k := fs.Int("k", 5, "recall@k")
	synthetic := fs.Int("synthetic", 0, "also benchmark N random 768-dim vectors (shows scaling)")
	seed := fs.Int64("seed", 1, "random seed for query sampling")
	if _, err := parse(fs, args); err != nil {
		return err
	}
	c.VectorIndex = "hnsw"
	idx, err := c.loadIndex()
	if err != nil {
		return err
	}
	h, ok := idx.VectorSearcher().(*index.HNSW)
	if !ok {
		return fmt.Errorf("HNSW index not loaded")
	}
	brute := index.NewBruteForce(idx)

	// Queries: every eval question plus random chunk texts.
	qs, err := eval.Load(*file)
	if err != nil {
		return err
	}
	var texts []string
	for _, q := range qs {
		texts = append(texts, q.Q)
	}
	_, chunks := idx.LiveChunks()
	r := rand.New(rand.NewSource(*seed))
	for i := 0; i < *nRandom && len(chunks) > 0; i++ {
		texts = append(texts, chunks[r.Intn(len(chunks))].Text)
	}
	vecs, err := c.embedder().EmbedQueries(ctx, texts)
	if err != nil {
		return err
	}

	res := benchQueries(vecs, *k, brute.Search, h.Search)
	fmt.Printf("Library: %d chunks, %d queries (%d eval questions + %d random chunk texts), k=%d\n",
		idx.Len(), len(vecs), len(qs), len(vecs)-len(qs), *k)
	fmt.Printf("HNSW M=%d efConstruction=%d efSearch=%d\n", hnswCfg.M, hnswCfg.EfConstruction, hnswCfg.EfSearch)
	res.print()

	if *synthetic > 0 {
		fmt.Printf("\nSynthetic: %d noisy copies of the real chunk embeddings (cosine ~0.8 to their source), 200 queries drawn the same way\n", *synthetic)
		data := augment(chunkVectors(idx), *synthetic, *seed+1)
		queries := augment(chunkVectors(idx), 200, *seed+2)
		start := time.Now()
		g := hnsw.New(hnswCfg, func(id int) []float32 { return data[id] })
		for i := range data {
			_ = g.Insert(i)
		}
		fmt.Printf("HNSW build: %s\n", time.Since(start).Round(time.Millisecond))
		bf := func(q []float32, k int) []index.Hit {
			hits := make([]index.Hit, len(data))
			for i, v := range data {
				hits[i] = index.Hit{Index: i, Score: index.Dot(v, q)}
			}
			return topHits(hits, k)
		}
		hs := func(q []float32, k int) []index.Hit {
			var out []index.Hit
			for _, x := range g.Search(q, k) {
				out = append(out, index.Hit{Index: x.ID, Score: x.Similarity})
			}
			return out
		}
		benchQueries(queries, *k, bf, hs).print()
	}
	return nil
}

type benchResult struct {
	recall           float64
	bruteUS, hnswUS  float64
	queries, perfect int
}

func (b benchResult) print() {
	fmt.Printf("recall@k: %.4f (%d/%d queries with identical top-k)\n", b.recall, b.perfect, b.queries)
	fmt.Printf("avg query latency: brute force %.1f µs · HNSW %.1f µs (%.1fx)\n", b.bruteUS, b.hnswUS, b.bruteUS/math.Max(b.hnswUS, 1e-9))
}

func benchQueries(qs [][]float32, k int, brute, hn func([]float32, int) []index.Hit) benchResult {
	var hit, total, perfect int
	var tb, th time.Duration
	for _, q := range qs {
		t0 := time.Now()
		want := brute(q, k)
		t1 := time.Now()
		got := hn(q, k)
		t2 := time.Now()
		tb += t1.Sub(t0)
		th += t2.Sub(t1)
		set := map[int]bool{}
		for _, w := range want {
			set[w.Index] = true
		}
		n := 0
		for _, g := range got {
			if set[g.Index] {
				n++
			}
		}
		hit += n
		total += len(want)
		if n == len(want) {
			perfect++
		}
	}
	us := func(d time.Duration) float64 { return float64(d.Microseconds()) / float64(len(qs)) }
	return benchResult{recall: float64(hit) / float64(total), bruteUS: us(tb), hnswUS: us(th), queries: len(qs), perfect: perfect}
}

func randomUnit(n, dim int, seed int64) [][]float32 {
	r := rand.New(rand.NewSource(seed))
	out := make([][]float32, n)
	for i := range out {
		v := make([]float32, dim)
		var s float64
		for j := range v {
			v[j] = float32(r.NormFloat64())
			s += float64(v[j]) * float64(v[j])
		}
		inv := float32(1 / math.Sqrt(s))
		for j := range v {
			v[j] *= inv
		}
		out[i] = v
	}
	return out
}

func topHits(hits []index.Hit, k int) []index.Hit {
	// partial selection is enough for a benchmark baseline
	for i := 0; i < k && i < len(hits); i++ {
		best := i
		for j := i + 1; j < len(hits); j++ {
			if hits[j].Score > hits[best].Score {
				best = j
			}
		}
		hits[i], hits[best] = hits[best], hits[i]
	}
	return hits[:min(k, len(hits))]
}

func chunkVectors(idx *index.Index) [][]float32 {
	pos, _ := idx.LiveChunks()
	out := make([][]float32, len(pos))
	for i, p := range pos {
		out[i] = idx.Vectors[p]
	}
	return out
}

// augment makes n vectors by adding Gaussian noise to random base vectors
// and renormalising. sigma = 0.75/sqrt(dim) gives cosine ~0.8 to the base,
// so the data keeps the clustered shape of real embeddings.
func augment(base [][]float32, n int, seed int64) [][]float32 {
	r := rand.New(rand.NewSource(seed))
	dim := len(base[0])
	sigma := 0.75 / math.Sqrt(float64(dim))
	out := make([][]float32, n)
	for i := range out {
		src := base[r.Intn(len(base))]
		v := make([]float32, dim)
		var s float64
		for j := range v {
			v[j] = src[j] + float32(r.NormFloat64()*sigma)
			s += float64(v[j]) * float64(v[j])
		}
		inv := float32(1 / math.Sqrt(s))
		for j := range v {
			v[j] *= inv
		}
		out[i] = v
	}
	return out
}
