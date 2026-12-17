package ingest

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/pritam-ago/nunatak/internal/index"
	"github.com/pritam-ago/nunatak/internal/index/hnsw"
)

type fakeEmbed struct{}

func (fakeEmbed) EmbedDocuments(_ context.Context, texts []string) ([][]float32, error) {
	out := make([][]float32, len(texts))
	for i, t := range texts {
		v := []float32{float32(len(t)%7) + 1, float32(len(t)%5) + 1, 1}
		n := float32(0)
		for _, x := range v {
			n += x * x
		}
		for j := range v {
			v[j] /= n
		}
		out[i] = v
	}
	return out, nil
}

func copyFile(t *testing.T, src, dst string) {
	t.Helper()
	in, err := os.Open(src)
	if err != nil {
		t.Skip("library PDF not present:", src)
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	io.Copy(out, in)
}

func TestReindexOnlyChangedDocuments(t *testing.T) {
	lib := t.TempDir()
	copyFile(t, filepath.Join("..", "..", "library", "montana-hypothermia.pdf"), filepath.Join(lib, "a.pdf"))
	copyFile(t, filepath.Join("..", "..", "library", "antarctic-treaty.pdf"), filepath.Join(lib, "b.pdf"))
	opt := DefaultOptions()

	var chunks []index.Chunk
	for _, f := range []string{"a.pdf", "b.pdf"} {
		cs, err := ChunkFile(filepath.Join(lib, f), opt)
		if err != nil {
			t.Fatal(err)
		}
		chunks = append(chunks, cs...)
	}
	vecs, _ := EmbedChunks(context.Background(), fakeEmbed{}, chunks, 8)
	idx, err := index.New("fake", chunks, vecs)
	if err != nil {
		t.Fatal(err)
	}
	idx.UseVectorSearcher(index.BuildHNSW(idx, hnsw.DefaultConfig()))
	before := idx.Len()
	bChunks := 0
	for _, c := range chunks {
		if c.Doc == "b" {
			bChunks++
		}
	}

	// "a" changed on the station (same file here: the point is that only
	// it is re-ingested), "b" untouched, "c" deleted.
	done, err := Reindex(context.Background(), idx, lib, []string{"a.pdf", "manifest.json"}, opt, fakeEmbed{})
	if err != nil {
		t.Fatal(err)
	}
	if len(done) != 1 || done[0] != "a" {
		t.Fatalf("reindexed %v", done)
	}
	if idx.Len() != before || idx.Tombstones() != before-bChunks {
		t.Fatalf("len %d (was %d), tombstones %d", idx.Len(), before, idx.Tombstones())
	}
	for _, c := range idx.Chunks[:len(chunks)] {
		if c.Doc == "b" && c.Deleted {
			t.Fatal("unchanged document b was touched")
		}
	}
	// Removing a document's file removes it from the index.
	os.Remove(filepath.Join(lib, "a.pdf"))
	if _, err := Reindex(context.Background(), idx, lib, []string{"a.pdf"}, opt, fakeEmbed{}); err != nil {
		t.Fatal(err)
	}
	if docs := idx.Docs(); len(docs) != 1 || docs[0] != "b" || idx.Len() != bChunks {
		t.Fatalf("after removal: docs %v len %d", docs, idx.Len())
	}
}
