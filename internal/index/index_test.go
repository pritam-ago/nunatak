package index

import (
	"context"
	"math"
	"path/filepath"
	"reflect"
	"testing"
)

func approx(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

func TestTokenize(t *testing.T) {
	got := Tokenize("The Antarctic Treaty, Article IV: claims & sovereignty!")
	want := []string{"antarctic", "treaty", "article", "iv", "claims", "sovereignty"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
}

func TestBM25ScoreMatchesFormula(t *testing.T) {
	docs := []string{
		"penguin colony on the ice",
		"ice shelf and ice sheet",
		"treaty signed in washington",
	}
	b := NewBM25(docs)
	if b.Stats.N != 3 || !approx(b.Stats.AvgDocLen, 10.0/3) {
		t.Fatalf("stats: %+v", b.Stats)
	}
	// Doc 1 has "ice" twice, length 4 ("ice shelf ice sheet"); df(ice)=2.
	idf := math.Log(1 + (3-2+0.5)/(2+0.5))
	norm := 1.2 * (1 - 0.75 + 0.75*4/(10.0/3))
	want := idf * 2 * 2.2 / (2 + norm)
	if got := b.Score(1, []string{"ice"}); !approx(got, want) {
		t.Fatalf("score: got %v want %v", got, want)
	}
	// Repeating a query term does not double-count it.
	if got := b.Score(1, []string{"ice", "ice"}); !approx(got, want) {
		t.Fatalf("repeated term: got %v want %v", got, want)
	}
}

func TestBM25SearchRanksRareTermsHigher(t *testing.T) {
	b := NewBM25([]string{
		"ice ice ice",
		"ice and a penguin",
		"weather report",
	})
	hits := b.Search("penguin ice", 10)
	if len(hits) != 2 || hits[0].Index != 1 {
		t.Fatalf("hits: %+v", hits)
	}
	if got := b.Search("the and of", 10); got != nil {
		t.Fatalf("stopword-only query should return nothing, got %+v", got)
	}
}

func TestRRFMerge(t *testing.T) {
	vec := []Hit{{Index: 1}, {Index: 2}, {Index: 3}}
	bm := []Hit{{Index: 3}, {Index: 1}, {Index: 4}}
	got := RRF(60, vec, bm)

	wantOrder := []int{1, 3, 2, 4}
	for i, f := range got {
		if f.Index != wantOrder[i] {
			t.Fatalf("order: got %+v", got)
		}
	}
	if !approx(got[0].Score, 1.0/61+1.0/62) {
		t.Fatalf("score doc1: %v", got[0].Score)
	}
	if !reflect.DeepEqual(got[0].Ranks, []int{1, 2}) || !reflect.DeepEqual(got[3].Ranks, []int{0, 3}) {
		t.Fatalf("ranks: %+v", got)
	}
}

func TestRRFTieBreak(t *testing.T) {
	// Docs 7 and 9 both appear once at rank 1: tie broken by index.
	got := RRF(60, []Hit{{Index: 9}}, []Hit{{Index: 7}})
	if got[0].Index != 7 || got[1].Index != 9 {
		t.Fatalf("tie break: %+v", got)
	}
}

func TestBruteForce(t *testing.T) {
	bf := &BruteForce{Vectors: [][]float32{{1, 0}, {0, 1}, {0.6, 0.8}}}
	hits := bf.Search([]float32{0, 1}, 2)
	if hits[0].Index != 1 || hits[1].Index != 2 || math.Abs(hits[1].Score-0.8) > 1e-6 {
		t.Fatalf("hits: %+v", hits)
	}
}

type fakeEmbedder struct{ v []float32 }

func (f fakeEmbedder) EmbedQuery(context.Context, string) ([]float32, error) { return f.v, nil }

func TestHybridAndStoreRoundTrip(t *testing.T) {
	chunks := []Chunk{
		{ChunkID: "a#p1#c1", Doc: "a", Page: 1, Text: "frostbite treatment warm the hands slowly"},
		{ChunkID: "a#p2#c1", Doc: "a", Page: 2, Text: "treaty signed in washington"},
		{ChunkID: "b#p1#c1", Doc: "b", Page: 1, Text: "penguins on ice"},
	}
	vecs := [][]float32{{1, 0}, {0, 1}, {0.6, 0.8}}
	idx, err := New("test-model", chunks, vecs)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "data", "index.json")
	if err := idx.Save(path); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(loaded.Docs(), []string{"a", "b"}) || loaded.BM25.N != 3 {
		t.Fatalf("loaded: docs %v stats %+v", loaded.Docs(), loaded.BM25)
	}

	h := NewHybrid(loaded, fakeEmbedder{v: []float32{1, 0}})
	r, err := h.Retrieve(context.Background(), "frostbite treatment", 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Results) != 2 || r.Results[0].Chunk.ChunkID != "a#p1#c1" || !approx(r.TopCosine, 1) {
		t.Fatalf("retrieval: %+v", r)
	}
	if r.Results[0].VecRank != 1 || r.Results[0].BM25Rank != 1 {
		t.Fatalf("ranks: %+v", r.Results[0])
	}
}
