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

func testIndex(t *testing.T) *Index {
	t.Helper()
	chunks := []Chunk{
		{ChunkID: "a#p1#c1", Doc: "a", Page: 1, Text: "frostbite treatment warm the hands slowly"},
		{ChunkID: "a#p2#c1", Doc: "a", Page: 2, Text: "treaty signed in washington"},
		{ChunkID: "b#p1#c1", Doc: "b", Page: 1, Text: "penguins on ice"},
	}
	idx, err := New("test-model", chunks, [][]float32{{1, 0}, {0, 1}, {0.6, 0.8}})
	if err != nil {
		t.Fatal(err)
	}
	return idx
}

func TestBruteForce(t *testing.T) {
	idx := testIndex(t)
	hits := NewBruteForce(idx).Search([]float32{0, 1}, 2)
	if hits[0].Index != 1 || hits[1].Index != 2 || math.Abs(hits[1].Score-0.8) > 1e-6 {
		t.Fatalf("hits: %+v", hits)
	}
}

type fakeEmbedder struct{ v []float32 }

func (f fakeEmbedder) EmbedQuery(context.Context, string) ([]float32, error) { return f.v, nil }

func TestHybridAndStoreRoundTrip(t *testing.T) {
	idx := testIndex(t)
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
	r, err := h.Retrieve(context.Background(), Query{Text: "frostbite treatment", K: 2})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Results) != 2 || r.Results[0].Chunk.ChunkID != "a#p1#c1" || !approx(r.TopCosine, 1) {
		t.Fatalf("retrieval: %+v", r)
	}
	if r.Results[0].VecRank != 1 || r.Results[0].BM25Rank != 1 {
		t.Fatalf("ranks: %+v", r.Results[0])
	}
	if !r.Signals.Agree || r.Signals.BM25Norm <= 0 {
		t.Fatalf("signals: %+v", r.Signals)
	}
}

func TestHybridSignalsDisagree(t *testing.T) {
	idx := testIndex(t)
	// The vector points at "treaty" (chunk 1) but the words match chunk 0.
	h := NewHybrid(idx, fakeEmbedder{v: []float32{0, 1}})
	r, _ := h.Retrieve(context.Background(), Query{Text: "frostbite", K: 3})
	if r.Signals.Agree {
		t.Fatalf("expected disagreement: %+v", r.Signals)
	}
}

func TestHybridFilterAndVectorsOnly(t *testing.T) {
	idx := testIndex(t)
	h := NewHybrid(idx, fakeEmbedder{v: []float32{1, 0}})
	r, _ := h.Retrieve(context.Background(), Query{Text: "frostbite", K: 3, Filter: func(c Chunk) bool { return c.Doc == "b" }})
	if len(r.Results) != 1 || r.Results[0].Chunk.Doc != "b" {
		t.Fatalf("filter: %+v", r.Results)
	}
	h.UseBM25 = false
	r, _ = h.Retrieve(context.Background(), Query{Text: "frostbite", K: 3})
	if r.Results[0].BM25Rank != 0 || r.Signals.BM25Norm != 0 {
		t.Fatalf("vectors only used BM25: %+v", r)
	}
}

func TestHybridRewritesAreFused(t *testing.T) {
	idx := testIndex(t)
	h := NewHybrid(idx, fakeEmbedder{v: []float32{0.6, 0.8}})
	r, _ := h.Retrieve(context.Background(), Query{Text: "zzz", Rewrites: []string{"washington treaty"}, K: 3})
	if r.Signals.BM25Norm <= 0 {
		t.Fatalf("rewrite did not reach BM25: %+v", r.Signals)
	}
}

func TestBM25IncrementalMatchesRebuild(t *testing.T) {
	texts := []string{"ice ice shelf", "penguin colony", "ice sheet melt", "treaty article"}
	inc := NewBM25(texts)
	inc.Remove(1)
	inc.Add("new penguin data on ice")
	fresh := NewBM25([]string{"ice ice shelf", "", "ice sheet melt", "treaty article", "new penguin data on ice"})
	fresh.Remove(1)
	if !reflect.DeepEqual(inc.Stats, fresh.Stats) {
		t.Fatalf("stats differ:\n inc %+v\nfresh %+v", inc.Stats, fresh.Stats)
	}
	q := Tokenize("penguin ice")
	for i := range texts {
		if !approx(inc.Score(i, q), fresh.Score(i, q)) {
			t.Fatalf("score %d differs", i)
		}
	}
	if inc.Score(1, q) != 0 {
		t.Fatal("removed doc still scores")
	}
}

func TestReplaceDoc(t *testing.T) {
	idx := testIndex(t)
	err := idx.ReplaceDoc("a", []Chunk{{ChunkID: "a#p9#c1", Doc: "a", Page: 9, Text: "crevasse rescue pulley"}}, [][]float32{{0.8, 0.6}})
	if err != nil {
		t.Fatal(err)
	}
	if idx.Len() != 2 || idx.Tombstones() != 2 || idx.BM25.N != 2 {
		t.Fatalf("len %d tombstones %d N %d", idx.Len(), idx.Tombstones(), idx.BM25.N)
	}
	h := NewHybrid(idx, fakeEmbedder{v: []float32{1, 0}})
	r, _ := h.Retrieve(context.Background(), Query{Text: "crevasse frostbite", K: 5})
	for _, res := range r.Results {
		if res.Chunk.Deleted || res.Chunk.Page == 1 && res.Chunk.Doc == "a" {
			t.Fatalf("deleted chunk returned: %+v", res.Chunk)
		}
	}
	if r.Results[0].Chunk.ChunkID != "a#p9#c1" {
		t.Fatalf("new chunk not first: %+v", r.Results)
	}
	idx.Compact()
	if len(idx.Chunks) != 2 || idx.Tombstones() != 0 {
		t.Fatalf("compact: %d chunks", len(idx.Chunks))
	}
}

func TestSynonyms(t *testing.T) {
	s := NewSynonyms(map[string][]string{"mining": {"mineral resource activities"}, "frozen fingers": {"frostbite"}})
	got := s.Expand(Tokenize("Is mining allowed with frozen fingers?"))
	want := []string{"mining", "allowed", "frozen", "fingers", "frostbite", "mineral", "resource", "activities"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v", got)
	}
	var none *Synonyms
	if got := none.Expand([]string{"x"}); !reflect.DeepEqual(got, []string{"x"}) {
		t.Fatalf("nil synonyms changed tokens: %v", got)
	}
	b := NewBM25([]string{"any activity relating to mineral resources shall be prohibited", "military bases"})
	hits, _ := b.SearchFiltered("is mining allowed", 5, NewSynonyms(map[string][]string{"mining": {"mineral resources activity"}}), nil)
	if len(hits) == 0 || hits[0].Index != 0 {
		t.Fatalf("synonym search: %+v", hits)
	}
}

func TestKeepLeaders(t *testing.T) {
	vec := []Hit{{Index: 1}, {Index: 2}, {Index: 3}, {Index: 4}}
	bm := []Hit{{Index: 9}, {Index: 2}, {Index: 3}, {Index: 4}}
	fused := RRF(60, vec, bm) // 9 is BM25 #1 but ranks last after fusion
	got := keepLeaders(fused, [][]Hit{vec, bm}, 3)
	var ids []int
	for _, f := range got {
		ids = append(ids, f.Index)
	}
	if !reflect.DeepEqual(ids, []int{2, 1, 9}) {
		t.Fatalf("leaders not kept: %v (fused %+v)", ids, fused)
	}
	found1, found9 := false, false
	for _, id := range ids {
		found1 = found1 || id == 1
		found9 = found9 || id == 9
	}
	if !found1 || !found9 {
		t.Fatalf("both list leaders must be kept: %v", ids)
	}
}
