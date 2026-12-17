// Package hnsw is a hand-written Hierarchical Navigable Small World index
// (Malkov & Yashunin, 2016) for cosine similarity over L2-normalised
// vectors. It has no third-party dependencies.
//
// Nodes are identified by small non-negative integers chosen by the caller
// (the chunk position in the Nunatak index). Vectors are not copied: the
// graph reads them through an accessor, so the caller owns storage.
// Deletion is a tombstone: deleted nodes still route searches but are
// never returned.
package hnsw

import (
	"container/heap"
	"encoding/gob"
	"fmt"
	"io"
	"math"
	"math/rand"
	"sort"
	"sync"
)

// Config are the build and search parameters.
type Config struct {
	M              int   // max links per node on layers > 0 (2M on layer 0)
	EfConstruction int   // candidate list size while inserting
	EfSearch       int   // candidate list size while searching
	Seed           int64 // random seed for level assignment
}

// DefaultConfig gives recall@5 >= 0.95 on Nunatak's data (see bench).
func DefaultConfig() Config { return Config{M: 16, EfConstruction: 200, EfSearch: 64, Seed: 1} }

// Node is one vector's place in the graph.
type Node struct {
	Present bool
	Deleted bool
	Level   int
	Links   [][]int32 // Links[layer] = neighbour ids
}

// Graph is an HNSW index.
type Graph struct {
	Config
	Nodes    []Node
	Entry    int
	MaxLevel int
	Count    int // present, not deleted

	vec func(id int) []float32
	rng *rand.Rand
	ml  float64
}

// New returns an empty graph that reads vectors through vec.
func New(cfg Config, vec func(id int) []float32) *Graph {
	if cfg.M < 2 {
		cfg.M = 2
	}
	if cfg.EfConstruction < cfg.M {
		cfg.EfConstruction = cfg.M
	}
	if cfg.EfSearch < 1 {
		cfg.EfSearch = 1
	}
	g := &Graph{Config: cfg, Entry: -1, vec: vec}
	g.init(int64(0))
	return g
}

func (g *Graph) init(salt int64) {
	g.rng = rand.New(rand.NewSource(g.Seed + salt))
	g.ml = 1 / math.Log(float64(g.M))
}

func (g *Graph) maxLinks(layer int) int {
	if layer == 0 {
		return 2 * g.M
	}
	return g.M
}

func (g *Graph) dist(a []float32, id int) float64 {
	return 1 - float64(Dot32(a, g.vec(id))) // cosine distance for unit vectors
}

// Dot32 is a float32 dot product, unrolled by four.
func Dot32(a, b []float32) float32 {
	n := min(len(a), len(b))
	var s0, s1, s2, s3 float32
	i := 0
	for ; i+4 <= n; i += 4 {
		s0 += a[i] * b[i]
		s1 += a[i+1] * b[i+1]
		s2 += a[i+2] * b[i+2]
		s3 += a[i+3] * b[i+3]
	}
	for ; i < n; i++ {
		s0 += a[i] * b[i]
	}
	return s0 + s1 + s2 + s3
}

// visitSet marks visited nodes with a generation counter, so clearing it
// is O(1). Sets are pooled: searches may run concurrently.
type visitSet struct {
	marks []uint32
	gen   uint32
}

var visitPool = sync.Pool{New: func() any { return &visitSet{} }}

func getVisitSet(n int) *visitSet {
	v := visitPool.Get().(*visitSet)
	if len(v.marks) < n {
		v.marks = make([]uint32, n+n/4)
		v.gen = 0
	}
	v.gen++
	if v.gen == 0 { // wrapped: reset
		clear(v.marks)
		v.gen = 1
	}
	return v
}

// visit marks id and reports whether it was already visited.
func (v *visitSet) visit(id int) bool {
	if v.marks[id] == v.gen {
		return true
	}
	v.marks[id] = v.gen
	return false
}

func (g *Graph) randomLevel() int {
	return int(math.Floor(-math.Log(1-g.rng.Float64()) * g.ml))
}

// Insert adds node id. Its vector must already be readable through the
// accessor. Inserting an id twice is an error.
func (g *Graph) Insert(id int) error {
	if id < 0 {
		return fmt.Errorf("hnsw: negative id %d", id)
	}
	for len(g.Nodes) <= id {
		g.Nodes = append(g.Nodes, Node{})
	}
	if g.Nodes[id].Present {
		return fmt.Errorf("hnsw: id %d already inserted", id)
	}
	level := g.randomLevel()
	g.Nodes[id] = Node{Present: true, Level: level, Links: make([][]int32, level+1)}
	g.Count++
	if g.Entry < 0 {
		g.Entry, g.MaxLevel = id, level
		return nil
	}

	q := g.vec(id)
	ep := []item{{id: g.Entry, d: g.dist(q, g.Entry)}}
	for l := g.MaxLevel; l > level; l-- {
		ep = g.searchLayer(q, ep, 1, l)
	}
	for l := min(level, g.MaxLevel); l >= 0; l-- {
		cands := g.searchLayer(q, ep, g.EfConstruction, l)
		neigh := g.selectNeighbors(cands, g.M)
		g.Nodes[id].Links[l] = ids(neigh)
		for _, n := range neigh {
			g.link(n.id, id, l)
		}
		ep = cands
	}
	if level > g.MaxLevel {
		g.Entry, g.MaxLevel = id, level
	}
	return nil
}

// link adds a back-link from node `from` to `to` on layer l, pruning with
// the neighbour heuristic if the node has too many links.
func (g *Graph) link(from, to, l int) {
	n := &g.Nodes[from]
	n.Links[l] = append(n.Links[l], int32(to))
	if len(n.Links[l]) <= g.maxLinks(l) {
		return
	}
	v := g.vec(from)
	cands := make([]item, len(n.Links[l]))
	for i, x := range n.Links[l] {
		cands[i] = item{id: int(x), d: g.dist(v, int(x))}
	}
	sortItems(cands)
	n.Links[l] = ids(g.selectNeighbors(cands, g.maxLinks(l)))
}

// selectNeighbors is the HNSW heuristic (algorithm 4): walk candidates from
// nearest, keep one if it is closer to the query than to every neighbour
// already kept (this spreads links in different directions), then top up
// with the nearest discarded candidates.
func (g *Graph) selectNeighbors(cands []item, m int) []item {
	if len(cands) <= m {
		return cands
	}
	var keep, discarded []item
	for _, c := range cands {
		if len(keep) >= m {
			break
		}
		cv := g.vec(c.id)
		good := true
		for _, k := range keep {
			if g.dist(cv, k.id) < c.d {
				good = false
				break
			}
		}
		if good {
			keep = append(keep, c)
		} else {
			discarded = append(discarded, c)
		}
	}
	for _, c := range discarded {
		if len(keep) >= m {
			break
		}
		keep = append(keep, c)
	}
	return keep
}

// searchLayer is a best-first search on one layer, returning up to ef
// nearest nodes (deleted ones included, since they still route), sorted.
func (g *Graph) searchLayer(q []float32, ep []item, ef, l int) []item {
	visited := getVisitSet(len(g.Nodes))
	defer visitPool.Put(visited)
	cand := &minHeap{}
	res := &maxHeap{}
	for _, e := range ep {
		visited.visit(e.id)
		heap.Push(cand, e)
		heap.Push(res, e)
		if res.Len() > ef {
			heap.Pop(res)
		}
	}
	for cand.Len() > 0 {
		c := heap.Pop(cand).(item)
		if res.Len() >= ef && c.d > (*res)[0].d {
			break
		}
		n := g.Nodes[c.id]
		if l >= len(n.Links) {
			continue
		}
		for _, x := range n.Links[l] {
			id := int(x)
			if visited.visit(id) {
				continue
			}
			d := g.dist(q, id)
			if res.Len() < ef || d < (*res)[0].d {
				heap.Push(cand, item{id: id, d: d})
				heap.Push(res, item{id: id, d: d})
				if res.Len() > ef {
					heap.Pop(res)
				}
			}
		}
	}
	out := make([]item, res.Len())
	copy(out, *res)
	sortItems(out)
	return out
}

// Result is a search hit.
type Result struct {
	ID         int
	Similarity float64 // cosine similarity
}

// Search returns the k most similar live nodes, best first.
func (g *Graph) Search(q []float32, k int) []Result {
	if g.Entry < 0 || k <= 0 {
		return nil
	}
	ep := []item{{id: g.Entry, d: g.dist(q, g.Entry)}}
	for l := g.MaxLevel; l > 0; l-- {
		ep = g.searchLayer(q, ep, 1, l)
	}
	ef := max(g.EfSearch, k)
	// Tombstones occupy result slots; widen the search to compensate.
	if dead := len(g.Nodes) - g.Count; dead > 0 {
		ef += min(dead, ef)
	}
	found := g.searchLayer(q, ep, ef, 0)
	out := make([]Result, 0, k)
	for _, it := range found {
		if g.Nodes[it.id].Deleted {
			continue
		}
		out = append(out, Result{ID: it.id, Similarity: 1 - it.d})
		if len(out) == k {
			break
		}
	}
	return out
}

// Delete marks a node as deleted.
func (g *Graph) Delete(id int) {
	if id >= 0 && id < len(g.Nodes) && g.Nodes[id].Present && !g.Nodes[id].Deleted {
		g.Nodes[id].Deleted = true
		g.Count--
	}
}

// Len is the number of live nodes.
func (g *Graph) Len() int { return g.Count }

// --- persistence ---

type fileFormat struct {
	Version  int
	Config   Config
	Nodes    []Node
	Entry    int
	MaxLevel int
	Count    int
	Meta     string // caller-defined consistency stamp
}

const formatVersion = 1

// Save writes the graph (not the vectors) with a caller-defined stamp.
func (g *Graph) Save(w io.Writer, meta string) error {
	return gob.NewEncoder(w).Encode(fileFormat{
		Version: formatVersion, Config: g.Config, Nodes: g.Nodes,
		Entry: g.Entry, MaxLevel: g.MaxLevel, Count: g.Count, Meta: meta,
	})
}

// Load reads a graph written by Save. It returns the stamp so the caller
// can check the graph matches its vectors.
func Load(r io.Reader, vec func(id int) []float32) (*Graph, string, error) {
	var f fileFormat
	if err := gob.NewDecoder(r).Decode(&f); err != nil {
		return nil, "", fmt.Errorf("hnsw: read graph: %w", err)
	}
	if f.Version != formatVersion {
		return nil, "", fmt.Errorf("hnsw: graph format v%d, want v%d", f.Version, formatVersion)
	}
	g := &Graph{Config: f.Config, Nodes: f.Nodes, Entry: f.Entry, MaxLevel: f.MaxLevel, Count: f.Count, vec: vec}
	g.init(int64(len(f.Nodes)))
	return g, f.Meta, nil
}

// --- helpers ---

type item struct {
	id int
	d  float64
}

// less orders by distance, then id, so results are deterministic.
func less(a, b item) bool {
	if a.d != b.d {
		return a.d < b.d
	}
	return a.id < b.id
}

func sortItems(s []item) { sort.Slice(s, func(i, j int) bool { return less(s[i], s[j]) }) }

func ids(s []item) []int32 {
	out := make([]int32, len(s))
	for i, it := range s {
		out[i] = int32(it.id)
	}
	return out
}

type minHeap []item

func (h minHeap) Len() int           { return len(h) }
func (h minHeap) Less(i, j int) bool { return less(h[i], h[j]) }
func (h minHeap) Swap(i, j int)      { h[i], h[j] = h[j], h[i] }
func (h *minHeap) Push(x any)        { *h = append(*h, x.(item)) }
func (h *minHeap) Pop() any {
	old := *h
	it := old[len(old)-1]
	*h = old[:len(old)-1]
	return it
}

type maxHeap []item

func (h maxHeap) Len() int           { return len(h) }
func (h maxHeap) Less(i, j int) bool { return less(h[j], h[i]) }
func (h maxHeap) Swap(i, j int)      { h[i], h[j] = h[j], h[i] }
func (h *maxHeap) Push(x any)        { *h = append(*h, x.(item)) }
func (h *maxHeap) Pop() any {
	old := *h
	it := old[len(old)-1]
	*h = old[:len(old)-1]
	return it
}
