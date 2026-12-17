// Package libview exposes the indexed library for browsing: documents,
// their text page by page exactly as indexed, the PDF files, retrieve-only
// search and library statistics. It reads the index; it changes nothing.
package libview

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/ledongthuc/pdf"

	"github.com/pritam-ago/nunatak/internal/answer"
	"github.com/pritam-ago/nunatak/internal/index"
	"github.com/pritam-ago/nunatak/internal/library"
)

// ErrNotFound is returned for unknown documents.
var ErrNotFound = errors.New("document not found")

// View reads the library and its index.
type View struct {
	Index     *index.Index
	LibDir    string
	IndexPath string
	Retriever index.Retriever
	Gate      answer.Gate

	mu    sync.Mutex
	pages map[string]pageCount // PDF path -> page count, cached by size+mtime
}

type pageCount struct {
	size  int64
	mtime time.Time
	n     int
}

// Doc describes one document.
type Doc struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	File      string    `json:"file"`
	Pages     int       `json:"pages"`
	TextPages int       `json:"text_pages"`
	Chunks    int       `json:"chunks"`
	Size      int64     `json:"size"`
	Ingested  time.Time `json:"ingested"`
	Tags      []string  `json:"tags"`
	Source    string    `json:"source,omitempty"`
	Preview   string    `json:"preview"`
}

// Title returns a readable title for a document, falling back to its id.
func (v *View) Title(doc string) string {
	m, err := library.LoadManifest(v.LibDir)
	if err == nil {
		if d, ok := m.Documents[doc]; ok && d.Title != "" {
			return d.Title
		}
	}
	return doc
}

// Titles returns all manifest titles (doc -> title).
func (v *View) Titles() map[string]string {
	out := map[string]string{}
	if m, err := library.LoadManifest(v.LibDir); err == nil {
		for id, d := range m.Documents {
			if d.Title != "" {
				out[id] = d.Title
			}
		}
	}
	return out
}

// filePath finds the PDF for an indexed document. The id must be the name
// of an indexed document and a plain file name: anything with a path
// separator or "..", or not in the index, is rejected.
func (v *View) filePath(id string) (string, error) {
	if id == "" || strings.ContainsAny(id, `/\:`) || strings.Contains(id, "..") || !library.SafeName(id+".pdf") {
		return "", ErrNotFound
	}
	known := false
	for _, d := range v.Index.Docs() {
		if d == id {
			known = true
			break
		}
	}
	if !known {
		return "", ErrNotFound
	}
	entries, err := os.ReadDir(v.LibDir)
	if err != nil {
		return "", err
	}
	for _, e := range entries {
		name := e.Name()
		if !e.IsDir() && strings.EqualFold(filepath.Ext(name), ".pdf") && strings.TrimSuffix(name, filepath.Ext(name)) == id {
			return filepath.Join(v.LibDir, name), nil
		}
	}
	return "", ErrNotFound
}

// FilePath returns the validated path of a document's PDF.
func (v *View) FilePath(id string) (string, error) { return v.filePath(id) }

// pdfPages counts a PDF's pages, cached by size and modification time.
func (v *View) pdfPages(path string) int {
	st, err := os.Stat(path)
	if err != nil {
		return 0
	}
	v.mu.Lock()
	if v.pages == nil {
		v.pages = map[string]pageCount{}
	}
	if c, ok := v.pages[path]; ok && c.size == st.Size() && c.mtime.Equal(st.ModTime()) {
		v.mu.Unlock()
		return c.n
	}
	v.mu.Unlock()
	n := func() (n int) {
		defer func() {
			if recover() != nil {
				n = 0
			}
		}()
		f, r, err := pdf.Open(path)
		if err != nil {
			return 0
		}
		defer f.Close()
		return r.NumPage()
	}()
	v.mu.Lock()
	v.pages[path] = pageCount{size: st.Size(), mtime: st.ModTime(), n: n}
	v.mu.Unlock()
	return n
}

// byDoc groups live chunks by document, in index order.
func (v *View) byDoc() (order []string, chunks map[string][]index.Chunk) {
	_, live := v.Index.LiveChunks()
	chunks = map[string][]index.Chunk{}
	for _, c := range live {
		if _, ok := chunks[c.Doc]; !ok {
			order = append(order, c.Doc)
		}
		chunks[c.Doc] = append(chunks[c.Doc], c)
	}
	return order, chunks
}

// Documents lists the indexed documents.
func (v *View) Documents() ([]Doc, error) {
	m, err := library.LoadManifest(v.LibDir)
	if err != nil {
		return nil, err
	}
	order, chunks := v.byDoc()
	out := []Doc{}
	for _, id := range order {
		cs := chunks[id]
		d := Doc{ID: id, Title: id, Chunks: len(cs), Ingested: v.Index.UpdatedAt, Tags: []string{}}
		if info, ok := m.Documents[id]; ok {
			if info.Title != "" {
				d.Title = info.Title
			}
			if info.Tags != nil {
				d.Tags = info.Tags
			}
			d.Source = info.Source
		}
		seen := map[int]bool{}
		for _, c := range cs {
			seen[c.Page] = true
		}
		d.TextPages = len(seen)
		if p, err := v.filePath(id); err == nil {
			d.File = filepath.Base(p)
			if st, err := os.Stat(p); err == nil {
				d.Size = st.Size()
			}
			d.Pages = v.pdfPages(p)
		}
		if len(cs) > 0 {
			d.Preview = clip(cs[0].Text, 240)
		}
		out = append(out, d)
	}
	return out, nil
}

func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	cut := n
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	if i := strings.LastIndexByte(s[:cut], ' '); i > n/2 {
		cut = i
	}
	return s[:cut] + "…"
}

// Segment is the part of one chunk not already shown by the previous chunk
// on the page (chunks overlap by about 150 characters).
type Segment struct {
	ChunkID string `json:"chunk_id"`
	Text    string `json:"text"`
	Overlap int    `json:"overlap"` // characters shared with the previous chunk
}

// Page is one PDF page as indexed.
type Page struct {
	Page     int       `json:"page"`
	Segments []Segment `json:"segments"`
}

// DocPages is a document's indexed text, page by page.
type DocPages struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Pages int    `json:"pages"`
	Items []Page `json:"items"`
}

// overlapLen is the longest prefix of cur that is a suffix of prev.
func overlapLen(prev, cur string) int {
	lim := min(len(prev), len(cur), 600)
	for k := lim; k > 0; k-- {
		if k < len(cur) && !utf8.RuneStart(cur[k]) {
			continue // not a character boundary
		}
		if strings.HasSuffix(prev, cur[:k]) {
			return k
		}
	}
	return 0
}

// segments removes the overlap between consecutive chunks of one page, so
// the concatenated segments read as the page text exactly as indexed.
func segments(cs []index.Chunk) []Segment {
	out := make([]Segment, 0, len(cs))
	for i, c := range cs {
		text, k := c.Text, 0
		if i > 0 {
			k = overlapLen(cs[i-1].Text, c.Text)
			text = strings.TrimLeft(c.Text[k:], " ")
		}
		out = append(out, Segment{ChunkID: c.ChunkID, Text: text, Overlap: k})
	}
	return out
}

// Pages returns a document's indexed text page by page, including pages
// with no extractable text (empty segments).
func (v *View) Pages(id string) (DocPages, error) {
	_, chunks := v.byDoc()
	cs, ok := chunks[id]
	if !ok {
		return DocPages{}, ErrNotFound
	}
	dp := DocPages{ID: id, Title: v.Title(id)}
	byPage := map[int][]index.Chunk{}
	last := 0
	for _, c := range cs {
		byPage[c.Page] = append(byPage[c.Page], c)
		last = max(last, c.Page)
	}
	if p, err := v.filePath(id); err == nil {
		dp.Pages = v.pdfPages(p)
	}
	dp.Pages = max(dp.Pages, last)
	for p := 1; p <= dp.Pages; p++ {
		dp.Items = append(dp.Items, Page{Page: p, Segments: segments(byPage[p])})
	}
	return dp, nil
}

// Hit is one search result.
type Hit struct {
	Doc      string  `json:"doc"`
	DocTitle string  `json:"doc_title"`
	Page     int     `json:"page"`
	ChunkID  string  `json:"chunk_id"`
	Text     string  `json:"text"`
	Score    float64 `json:"score"` // cosine
	BM25     float64 `json:"bm25"`
	VecRank  int     `json:"vec_rank"`
	BM25Rank int     `json:"bm25_rank"`
}

// SearchResult is a retrieve-only search: no LLM call.
type SearchResult struct {
	Query string              `json:"query"`
	Gate  answer.GateDecision `json:"gate"`
	MS    float64             `json:"ms"`
	Hits  []Hit               `json:"hits"`
}

// Search runs the hybrid retriever without the LLM.
func (v *View) Search(ctx context.Context, q string, k int) (SearchResult, error) {
	if k <= 0 || k > 50 {
		k = 10
	}
	start := time.Now()
	ret, err := v.Retriever.Retrieve(ctx, index.Query{Text: q, K: k})
	if err != nil {
		return SearchResult{}, err
	}
	res := SearchResult{Query: q, Gate: v.Gate.Decide(ret.Signals), Hits: []Hit{}}
	titles := v.Titles()
	for _, r := range ret.Results {
		t := titles[r.Chunk.Doc]
		if t == "" {
			t = r.Chunk.Doc
		}
		res.Hits = append(res.Hits, Hit{Doc: r.Chunk.Doc, DocTitle: t, Page: r.Chunk.Page, ChunkID: r.Chunk.ChunkID,
			Text: r.Chunk.Text, Score: r.Cosine, BM25: r.BM25, VecRank: r.VecRank, BM25Rank: r.BM25Rank})
	}
	res.MS = float64(time.Since(start).Microseconds()) / 1000
	return res, nil
}

// Stats are library-level aggregates for the Insights view.
type Stats struct {
	Documents  int        `json:"documents"`
	Pages      int        `json:"pages"`
	Passages   int        `json:"passages"`
	Words      int        `json:"words"`
	IndexBytes int64      `json:"index_bytes"`
	Dims       int        `json:"dims"`
	LastIngest time.Time  `json:"last_ingest"`
	PerDoc     []DocCount `json:"per_doc"`
	// LengthHist counts passages by length in characters: bucket i covers
	// [i*100, (i+1)*100); the last bucket holds everything longer.
	LengthHist []int  `json:"length_hist"`
	VectorKind string `json:"vector_index"`
}

// DocCount is passages per document.
type DocCount struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Passages int    `json:"passages"`
}

// LibraryStats computes the library aggregates.
func (v *View) LibraryStats() (Stats, error) {
	docs, err := v.Documents()
	if err != nil {
		return Stats{}, err
	}
	s := Stats{Documents: len(docs), Passages: v.Index.Len(), Dims: v.Index.Dim, LastIngest: v.Index.UpdatedAt,
		LengthHist: make([]int, 10), PerDoc: []DocCount{}, VectorKind: v.Index.VectorSearcher().Name()}
	for _, d := range docs {
		s.Pages += d.Pages
		s.PerDoc = append(s.PerDoc, DocCount{ID: d.ID, Title: d.Title, Passages: d.Chunks})
	}
	sort.SliceStable(s.PerDoc, func(a, b int) bool { return s.PerDoc[a].Passages > s.PerDoc[b].Passages })
	_, chunks := v.byDoc()
	for _, cs := range chunks {
		byPage := map[int][]index.Chunk{}
		var pages []int
		for _, c := range cs {
			if _, ok := byPage[c.Page]; !ok {
				pages = append(pages, c.Page)
			}
			byPage[c.Page] = append(byPage[c.Page], c)
			b := min(len(c.Text)/100, len(s.LengthHist)-1)
			s.LengthHist[b]++
		}
		for _, p := range pages {
			for _, seg := range segments(byPage[p]) {
				s.Words += len(strings.Fields(seg.Text))
			}
		}
	}
	for _, p := range []string{v.IndexPath, strings.TrimSuffix(v.IndexPath, filepath.Ext(v.IndexPath)) + ".hnsw"} {
		if st, err := os.Stat(p); err == nil {
			s.IndexBytes += st.Size()
		}
	}
	return s, nil
}

// String implements fmt.Stringer for logs.
func (d Doc) String() string { return fmt.Sprintf("%s (%d chunks)", d.ID, d.Chunks) }
