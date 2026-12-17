package index

import (
	"math"
	"sort"
	"strings"
	"unicode"
)

// BM25 parameters.
const (
	BM25K1 = 1.2
	BM25B  = 0.75
)

var stopwords = map[string]bool{}

func init() {
	for _, w := range strings.Fields(`a an and are as at be been but by can could did do does for from had has have
		how i if in into is it its may me might must my no not of on or our shall should so such than that the
		their them then there these they this those to was we were what when where which who whom why will with
		would you your about any all also`) {
		stopwords[w] = true
	}
}

// Tokenize lowercases text, splits on anything that is not a letter or digit
// and drops stopwords.
func Tokenize(text string) []string {
	fields := strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	out := fields[:0]
	for _, f := range fields {
		if !stopwords[f] {
			out = append(out, f)
		}
	}
	return out
}

// BM25Stats are the corpus statistics persisted with the index.
type BM25Stats struct {
	N         int            `json:"n"` // live documents
	TotalLen  int            `json:"total_len"`
	AvgDocLen float64        `json:"avg_doc_len"`
	DocLens   []int          `json:"doc_lens"`
	DocFreq   map[string]int `json:"doc_freq"`
}

// BM25 is an in-memory BM25 index. Documents are addressed by position and
// can be added and removed incrementally.
type BM25 struct {
	Stats   BM25Stats
	tf      []map[string]int // term frequencies per document; nil if removed
	removed []bool
}

// NewBM25 builds the index and its statistics from document texts.
func NewBM25(texts []string) *BM25 {
	b := &BM25{Stats: BM25Stats{DocFreq: map[string]int{}}}
	for _, t := range texts {
		b.Add(t)
	}
	return b
}

// Add appends a document and updates the statistics.
func (b *BM25) Add(text string) {
	toks := Tokenize(text)
	tf := make(map[string]int, len(toks))
	for _, tok := range toks {
		tf[tok]++
	}
	for tok := range tf {
		b.Stats.DocFreq[tok]++
	}
	b.tf = append(b.tf, tf)
	b.removed = append(b.removed, false)
	b.Stats.DocLens = append(b.Stats.DocLens, len(toks))
	b.Stats.N++
	b.Stats.TotalLen += len(toks)
	b.updateAvg()
}

// Remove takes document i out of the statistics and of search results.
func (b *BM25) Remove(i int) {
	if i < 0 || i >= len(b.tf) || b.removed[i] {
		return
	}
	for tok := range b.tf[i] {
		if b.Stats.DocFreq[tok]--; b.Stats.DocFreq[tok] <= 0 {
			delete(b.Stats.DocFreq, tok)
		}
	}
	b.Stats.TotalLen -= b.Stats.DocLens[i]
	b.Stats.DocLens[i] = 0
	b.Stats.N--
	b.tf[i] = nil
	b.removed[i] = true
	b.updateAvg()
}

func (b *BM25) updateAvg() {
	if b.Stats.N > 0 {
		b.Stats.AvgDocLen = float64(b.Stats.TotalLen) / float64(b.Stats.N)
	} else {
		b.Stats.AvgDocLen = 0
	}
}

// IDF is the BM25 inverse document frequency, always positive.
func (b *BM25) IDF(term string) float64 {
	n := float64(b.Stats.N)
	df := float64(b.Stats.DocFreq[term])
	return math.Log(1 + (n-df+0.5)/(df+0.5))
}

// Score is the BM25 score of document i for the tokenised query.
func (b *BM25) Score(i int, query []string) float64 {
	if b.Stats.AvgDocLen == 0 || b.removed[i] {
		return 0
	}
	dl := float64(b.Stats.DocLens[i])
	norm := BM25K1 * (1 - BM25B + BM25B*dl/b.Stats.AvgDocLen)
	var s float64
	seen := map[string]bool{}
	for _, q := range query {
		if seen[q] {
			continue
		}
		seen[q] = true
		f := float64(b.tf[i][q])
		if f == 0 {
			continue
		}
		s += b.IDF(q) * f * (BM25K1 + 1) / (f + norm)
	}
	return s
}

// Search returns the top k documents with a positive score, best first.
func (b *BM25) Search(query string, k int) []Hit {
	hits, _ := b.SearchFiltered(query, k, nil, nil)
	return hits
}

// SearchFiltered is Search with synonym expansion and an optional filter on
// document positions. It also returns the number of distinct query terms
// searched, for normalising scores.
func (b *BM25) SearchFiltered(query string, k int, syn *Synonyms, accept func(int) bool) ([]Hit, int) {
	q := syn.Expand(Tokenize(query))
	if len(q) == 0 {
		return nil, 0
	}
	var hits []Hit
	for i := range b.tf {
		if b.removed[i] || (accept != nil && !accept(i)) {
			continue
		}
		if s := b.Score(i, q); s > 0 {
			hits = append(hits, Hit{Index: i, Score: s})
		}
	}
	return topK(hits, k), distinct(q)
}

func distinct(toks []string) int {
	seen := map[string]bool{}
	for _, t := range toks {
		seen[t] = true
	}
	return len(seen)
}

// topK sorts hits by score (ties by index) and keeps the first k.
func topK(hits []Hit, k int) []Hit {
	sort.Slice(hits, func(a, c int) bool {
		if hits[a].Score != hits[c].Score {
			return hits[a].Score > hits[c].Score
		}
		return hits[a].Index < hits[c].Index
	})
	if k > 0 && len(hits) > k {
		hits = hits[:k]
	}
	return hits
}
