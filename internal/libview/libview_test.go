package libview

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pritam-ago/nunatak/internal/answer"
	"github.com/pritam-ago/nunatak/internal/index"
	"github.com/pritam-ago/nunatak/internal/ingest"
)

func sentences(n int) string {
	var b strings.Builder
	for i := 0; i < n; i++ {
		b.WriteString("Sentence number ")
		b.WriteString(strings.Repeat("x", i%9+1))
		b.WriteString(" describes the polar treaty rules in detail. ")
	}
	return strings.TrimSpace(b.String())
}

func TestSegmentsRebuildIndexedText(t *testing.T) {
	text := sentences(50)
	var cs []index.Chunk
	for i, s := range ingest.SplitText(text, 800, 150) {
		cs = append(cs, index.Chunk{ChunkID: "d#p1#c" + string(rune('a'+i)), Doc: "d", Page: 1, Text: s})
	}
	if len(cs) < 3 {
		t.Fatalf("want several chunks, got %d", len(cs))
	}
	segs := segments(cs)
	var parts []string
	for i, s := range segs {
		if i > 0 && s.Overlap == 0 {
			t.Errorf("chunk %d: no overlap found", i)
		}
		parts = append(parts, s.Text)
	}
	if got := strings.Join(parts, " "); got != ingest.Normalize(text) {
		t.Fatalf("segments do not rebuild the text:\n got %q\nwant %q", got[:200], text[:200])
	}
}

type fakeEmb struct{}

func (fakeEmb) EmbedQuery(context.Context, string) ([]float32, error) { return []float32{1, 0}, nil }

func testView(t *testing.T) *View {
	t.Helper()
	dir := t.TempDir()
	lib := filepath.Join(dir, "library")
	os.MkdirAll(lib, 0o755)
	os.WriteFile(filepath.Join(lib, "alpha.pdf"), []byte("%PDF-1.4 not really"), 0o644)
	os.WriteFile(filepath.Join(dir, "secret.pdf"), []byte("secret"), 0o644)
	os.WriteFile(filepath.Join(lib, "manifest.json"), []byte(`{"documents":{"alpha":{"title":"Alpha Treaty","tags":["treaty"]}}}`), 0o644)
	idx, err := index.New("fake", []index.Chunk{
		{ChunkID: "alpha#p1#c1", Doc: "alpha", Page: 1, Text: "Antarctica shall be used for peaceful purposes only."},
		{ChunkID: "alpha#p3#c1", Doc: "alpha", Page: 3, Text: "Nuclear explosions are prohibited."},
	}, [][]float32{{1, 0}, {0.6, 0.8}})
	if err != nil {
		t.Fatal(err)
	}
	return &View{Index: idx, LibDir: lib, IndexPath: filepath.Join(dir, "index.json"),
		Retriever: index.NewHybrid(idx, fakeEmb{}), Gate: answer.DefaultGate}
}

func TestFilePathRejectsTraversal(t *testing.T) {
	v := testView(t)
	if p, err := v.FilePath("alpha"); err != nil || filepath.Base(p) != "alpha.pdf" {
		t.Fatalf("alpha: %q %v", p, err)
	}
	for _, bad := range []string{"../secret", `..\secret`, "..", "", "alpha/../../secret", "C:secret", "beta", ".alpha", "manifest"} {
		if p, err := v.FilePath(bad); err == nil {
			t.Errorf("FilePath(%q) = %q, want rejection", bad, p)
		}
	}
}

func TestDocumentsPagesSearchStats(t *testing.T) {
	v := testView(t)
	docs, err := v.Documents()
	if err != nil || len(docs) != 1 {
		t.Fatalf("docs %v %v", docs, err)
	}
	d := docs[0]
	if d.Title != "Alpha Treaty" || d.File != "alpha.pdf" || d.Chunks != 2 || d.TextPages != 2 || d.Tags[0] != "treaty" || d.Size == 0 {
		t.Fatalf("doc: %+v", d)
	}
	dp, err := v.Pages("alpha")
	if err != nil || dp.Pages != 3 || len(dp.Items) != 3 || len(dp.Items[1].Segments) != 0 || dp.Items[2].Segments[0].ChunkID != "alpha#p3#c1" {
		t.Fatalf("pages: %+v %v", dp, err)
	}
	if _, err := v.Pages("nope"); err != ErrNotFound {
		t.Fatalf("unknown doc: %v", err)
	}
	res, err := v.Search(context.Background(), "peaceful purposes", 5)
	if err != nil || len(res.Hits) == 0 || res.Hits[0].DocTitle != "Alpha Treaty" || res.Hits[0].Page != 1 {
		t.Fatalf("search: %+v %v", res, err)
	}
	s, err := v.LibraryStats()
	if err != nil || s.Documents != 1 || s.Passages != 2 || s.Words < 8 || s.Dims != 2 || s.LengthHist[0] != 2 {
		t.Fatalf("stats: %+v %v", s, err)
	}
}
