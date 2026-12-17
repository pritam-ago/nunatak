package hnsw

import (
	"bytes"
	"math"
	"math/rand"
	"reflect"
	"sort"
	"testing"
)

func randomVectors(n, dim int, seed int64) [][]float32 {
	r := rand.New(rand.NewSource(seed))
	out := make([][]float32, n)
	for i := range out {
		v := make([]float32, dim)
		var s float64
		for j := range v {
			v[j] = float32(r.NormFloat64())
			s += float64(v[j]) * float64(v[j])
		}
		for j := range v {
			v[j] /= float32(math.Sqrt(s))
		}
		out[i] = v
	}
	return out
}

func build(t *testing.T, vecs [][]float32, cfg Config) *Graph {
	t.Helper()
	g := New(cfg, func(id int) []float32 { return vecs[id] })
	for i := range vecs {
		if err := g.Insert(i); err != nil {
			t.Fatal(err)
		}
	}
	return g
}

func bruteTopK(vecs [][]float32, q []float32, k int, skip map[int]bool) []int {
	type s struct {
		id  int
		sim float64
	}
	var all []s
	for i, v := range vecs {
		if skip[i] {
			continue
		}
		var d float64
		for j := range v {
			d += float64(v[j]) * float64(q[j])
		}
		all = append(all, s{i, d})
	}
	sort.Slice(all, func(a, b int) bool { return all[a].sim > all[b].sim })
	out := make([]int, 0, k)
	for i := 0; i < k && i < len(all); i++ {
		out = append(out, all[i].id)
	}
	return out
}

func recall(g *Graph, vecs, queries [][]float32, k int, skip map[int]bool) float64 {
	hit, total := 0, 0
	for _, q := range queries {
		want := map[int]bool{}
		for _, id := range bruteTopK(vecs, q, k, skip) {
			want[id] = true
		}
		for _, r := range g.Search(q, k) {
			if want[r.ID] {
				hit++
			}
		}
		total += len(want)
	}
	return float64(hit) / float64(total)
}

func TestGraphInvariants(t *testing.T) {
	vecs := randomVectors(600, 16, 1)
	g := build(t, vecs, Config{M: 8, EfConstruction: 64, EfSearch: 32, Seed: 7})

	if !g.Nodes[g.Entry].Present || g.Nodes[g.Entry].Level != g.MaxLevel {
		t.Fatalf("entry %d does not have the max level %d", g.Entry, g.MaxLevel)
	}
	for id, n := range g.Nodes {
		if !n.Present {
			t.Fatalf("node %d missing", id)
		}
		if n.Level > g.MaxLevel || len(n.Links) != n.Level+1 {
			t.Fatalf("node %d: level %d, %d link layers", id, n.Level, len(n.Links))
		}
		for l, links := range n.Links {
			if len(links) > g.maxLinks(l) {
				t.Fatalf("node %d layer %d has %d links > %d", id, l, len(links), g.maxLinks(l))
			}
			seen := map[int32]bool{}
			for _, x := range links {
				if int(x) == id {
					t.Fatalf("node %d links to itself", id)
				}
				if seen[x] {
					t.Fatalf("node %d has duplicate link %d", id, x)
				}
				seen[x] = true
				if g.Nodes[x].Level < l {
					t.Fatalf("node %d layer %d links to %d which has level %d", id, l, x, g.Nodes[x].Level)
				}
			}
		}
	}
	// Every node is reachable from the entry point on layer 0.
	seen := map[int]bool{g.Entry: true}
	queue := []int{g.Entry}
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		for _, x := range g.Nodes[id].Links[0] {
			if !seen[int(x)] {
				seen[int(x)] = true
				queue = append(queue, int(x))
			}
		}
	}
	if len(seen) != len(vecs) {
		t.Fatalf("only %d of %d nodes reachable on layer 0", len(seen), len(vecs))
	}
	// Level distribution is roughly geometric: most nodes on layer 0 only.
	l0 := 0
	for _, n := range g.Nodes {
		if n.Level == 0 {
			l0++
		}
	}
	if l0 < len(vecs)/2 {
		t.Fatalf("only %d/%d nodes on layer 0 only", l0, len(vecs))
	}
}

func TestDeterministicBuild(t *testing.T) {
	vecs := randomVectors(300, 16, 2)
	cfg := Config{M: 8, EfConstruction: 50, EfSearch: 32, Seed: 42}
	a, b := build(t, vecs, cfg), build(t, vecs, cfg)
	if !reflect.DeepEqual(a.Nodes, b.Nodes) || a.Entry != b.Entry {
		t.Fatal("same seed and data built different graphs")
	}
	cfg.Seed = 43
	if c := build(t, vecs, cfg); reflect.DeepEqual(a.Nodes, c.Nodes) {
		t.Fatal("different seeds built identical graphs (seed unused?)")
	}
}

func TestRecallSynthetic(t *testing.T) {
	vecs := randomVectors(3000, 32, 3)
	queries := randomVectors(200, 32, 4)
	g := build(t, vecs, DefaultConfig())
	if r := recall(g, vecs, queries, 5, nil); r < 0.95 {
		t.Fatalf("recall@5 = %.3f, want >= 0.95", r)
	}
	if r := recall(g, vecs, queries, 10, nil); r < 0.95 {
		t.Fatalf("recall@10 = %.3f, want >= 0.95", r)
	}
}

func TestDeleteAndInsertAfterBuild(t *testing.T) {
	vecs := randomVectors(1200, 32, 5)
	g := New(DefaultConfig(), func(id int) []float32 { return vecs[id] })
	for i := 0; i < 1000; i++ {
		if err := g.Insert(i); err != nil {
			t.Fatal(err)
		}
	}
	deleted := map[int]bool{}
	for i := 0; i < 1000; i += 4 {
		g.Delete(i)
		deleted[i] = true
	}
	for i := 1000; i < 1200; i++ {
		if err := g.Insert(i); err != nil {
			t.Fatal(err)
		}
	}
	if g.Len() != 1200-250 {
		t.Fatalf("len %d", g.Len())
	}
	queries := randomVectors(100, 32, 6)
	for _, q := range queries {
		for _, r := range g.Search(q, 5) {
			if deleted[r.ID] {
				t.Fatalf("deleted node %d returned", r.ID)
			}
		}
	}
	if r := recall(g, vecs, queries, 5, deleted); r < 0.95 {
		t.Fatalf("recall@5 after updates = %.3f", r)
	}
	if err := g.Insert(5); err == nil {
		t.Fatal("re-inserting an id must fail")
	}
}

func TestSaveLoad(t *testing.T) {
	vecs := randomVectors(200, 16, 8)
	g := build(t, vecs, DefaultConfig())
	var buf bytes.Buffer
	if err := g.Save(&buf, "stamp-1"); err != nil {
		t.Fatal(err)
	}
	h, meta, err := Load(&buf, func(id int) []float32 { return vecs[id] })
	if err != nil || meta != "stamp-1" {
		t.Fatalf("load: %v meta %q", err, meta)
	}
	q := randomVectors(1, 16, 9)[0]
	if !reflect.DeepEqual(g.Search(q, 5), h.Search(q, 5)) {
		t.Fatal("loaded graph searches differently")
	}
}

func TestEmptyAndTiny(t *testing.T) {
	g := New(DefaultConfig(), func(int) []float32 { return []float32{1, 0} })
	if got := g.Search([]float32{1, 0}, 3); got != nil {
		t.Fatalf("empty search: %v", got)
	}
	if err := g.Insert(0); err != nil {
		t.Fatal(err)
	}
	if got := g.Search([]float32{1, 0}, 3); len(got) != 1 || got[0].ID != 0 {
		t.Fatalf("one-node search: %v", got)
	}
}
