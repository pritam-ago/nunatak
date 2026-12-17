package index

import "sort"

// DefaultRRFK is the Reciprocal Rank Fusion constant.
const DefaultRRFK = 60

// Fused is one document after Reciprocal Rank Fusion.
type Fused struct {
	Index int
	Score float64
	Ranks []int // 1-based rank in each input list, 0 if absent
}

// RRF merges ranked lists: each document scores the sum of 1/(k + rank) over
// the lists it appears in. Output is sorted by fused score, ties broken by
// the best single rank and then by index, so results are deterministic.
func RRF(k int, lists ...[]Hit) []Fused {
	if k <= 0 {
		k = DefaultRRFK
	}
	byIdx := map[int]*Fused{}
	var order []*Fused
	for li, list := range lists {
		for r, h := range list {
			f, ok := byIdx[h.Index]
			if !ok {
				f = &Fused{Index: h.Index, Ranks: make([]int, len(lists))}
				byIdx[h.Index] = f
				order = append(order, f)
			}
			if f.Ranks[li] != 0 {
				continue // duplicate within one list: keep the better rank
			}
			f.Ranks[li] = r + 1
			f.Score += 1 / float64(k+r+1)
		}
	}
	out := make([]Fused, len(order))
	for i, f := range order {
		out[i] = *f
	}
	sort.Slice(out, func(a, b int) bool {
		if out[a].Score != out[b].Score {
			return out[a].Score > out[b].Score
		}
		ba, bb := bestRank(out[a].Ranks), bestRank(out[b].Ranks)
		if ba != bb {
			return ba < bb
		}
		return out[a].Index < out[b].Index
	})
	return out
}

func bestRank(ranks []int) int {
	best := 0
	for _, r := range ranks {
		if r > 0 && (best == 0 || r < best) {
			best = r
		}
	}
	return best
}
