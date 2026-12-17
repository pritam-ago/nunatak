package library

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
)

func write(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, dir, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestMerkleTree(t *testing.T) {
	a := NewTree([]Leaf{{Name: "b.pdf", FileHash: "2"}, {Name: "a.pdf", FileHash: "1"}, {Name: "c.pdf", FileHash: "3"}})
	b := NewTree([]Leaf{{Name: "a.pdf", FileHash: "1"}, {Name: "b.pdf", FileHash: "2"}, {Name: "c.pdf", FileHash: "3"}})
	if a.Root() != b.Root() {
		t.Fatal("leaf order changed the root")
	}
	if a.Depth() != 3 || len(a.Levels[1]) != 2 || a.Levels[1][1] != a.Levels[0][2] {
		t.Fatalf("odd node not carried up: %v", a.Levels)
	}
	c := NewTree([]Leaf{{Name: "a.pdf", FileHash: "1"}, {Name: "b.pdf", FileHash: "X"}, {Name: "c.pdf", FileHash: "3"}})
	if c.Root() == a.Root() || c.Levels[1][1] != a.Levels[1][1] {
		t.Fatal("a changed leaf must change the root but not unrelated subtrees")
	}
	renamed := NewTree([]Leaf{{Name: "z.pdf", FileHash: "1"}, {Name: "b.pdf", FileHash: "2"}, {Name: "c.pdf", FileHash: "3"}})
	if renamed.Root() == a.Root() {
		t.Fatal("renaming a file must change the root")
	}
	if got := a.LeavesUnder(1, 0); len(got) != 2 || got[0].Name != "a.pdf" {
		t.Fatalf("LeavesUnder: %v", got)
	}
	if NewTree(nil).Root() == "" {
		t.Fatal("empty tree needs a root")
	}
}

func TestSafeName(t *testing.T) {
	for name, want := range map[string]bool{
		"a.pdf": true, "manifest.json": true, "../a.pdf": false, `..\a.pdf`: false, "sub/a.pdf": false,
		".hidden.pdf": false, "notes.txt": false, "C:a.pdf": false,
	} {
		if SafeName(name) != want {
			t.Errorf("SafeName(%q) = %v", name, !want)
		}
	}
}

// stationAndField sets up two temporary libraries and a station on localhost.
func stationAndField(t *testing.T, handler func(http.Handler) http.Handler) (station, field string, srv *httptest.Server) {
	t.Helper()
	station, field = t.TempDir(), t.TempDir()
	h := StationHandler(station)
	if handler != nil {
		h = handler(h)
	}
	srv = httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return station, field, srv
}

func TestSyncDownloadsOnlyNewAndChangedFiles(t *testing.T) {
	station, field, srv := stationAndField(t, nil)
	for i := 0; i < 9; i++ {
		write(t, station, fmt.Sprintf("doc%d.pdf", i), fmt.Sprintf("content %d", i))
		write(t, field, fmt.Sprintf("doc%d.pdf", i), fmt.Sprintf("content %d", i))
	}
	write(t, station, "doc3.pdf", "content 3, revised")            // changed
	write(t, station, "new-manual.pdf", "a new safety manual")     // new
	write(t, station, "manifest.json", `{"documents":{}}`)         // new
	write(t, field, "field-notes.pdf", "only on the field laptop") // local only
	write(t, station, "README.txt", "not synced")

	c := &Client{Station: srv.URL, Dir: field}
	res, err := c.Sync(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"doc3.pdf", "manifest.json", "new-manual.pdf"}; !reflect.DeepEqual(res.Downloaded, want) {
		t.Fatalf("downloaded %v, want %v", res.Downloaded, want)
	}
	if !reflect.DeepEqual(res.LocalOnly, []string{"field-notes.pdf"}) {
		t.Fatalf("local only: %v", res.LocalOnly)
	}
	if read(t, field, "doc3.pdf") != "content 3, revised" || read(t, field, "new-manual.pdf") != "a new safety manual" {
		t.Fatal("downloaded content wrong")
	}
	if _, err := os.Stat(filepath.Join(field, "README.txt")); err == nil {
		t.Fatal("non-library file synced")
	}
	// Unchanged subtrees were skipped: fewer node requests than a full walk.
	full := 0
	tr, _ := BuildTree(station)
	for _, l := range tr.Levels {
		full += len(l)
	}
	if res.Requests >= full {
		t.Fatalf("walked %d nodes, full tree has %d: no subtree was skipped", res.Requests, full)
	}

	// Second sync: nothing to download (local-only file keeps roots apart).
	res, err = c.Sync(context.Background())
	if err != nil || len(res.Downloaded) != 0 {
		t.Fatalf("second sync downloaded %v (err %v)", res.Downloaded, err)
	}
	// Without the local-only file the roots match and no walk happens.
	os.Remove(filepath.Join(field, "field-notes.pdf"))
	res, err = c.Sync(context.Background())
	if err != nil || !res.InSync || res.Requests != 1 {
		t.Fatalf("expected matching roots: %+v err %v", res, err)
	}
}

// dropOnce cuts the first full download of a file after half its bytes.
func dropOnce(name string, dropped *atomic.Bool, ranges *atomic.Int32) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/files/"+name {
				next.ServeHTTP(w, r)
				return
			}
			if r.Header.Get("Range") != "" {
				ranges.Add(1)
			}
			if dropped.Load() {
				next.ServeHTTP(w, r)
				return
			}
			dropped.Store(true)
			rec := httptest.NewRecorder()
			next.ServeHTTP(rec, r)
			body := rec.Body.Bytes()
			w.Header().Set("Content-Length", fmt.Sprint(len(body)))
			w.WriteHeader(http.StatusOK)
			w.Write(body[:len(body)/2])
			w.(http.Flusher).Flush()
			conn, _, err := w.(http.Hijacker).Hijack() // the link drops
			if err == nil {
				conn.Close()
			}
		})
	}
}

func TestSyncResumesAfterLinkDrop(t *testing.T) {
	var dropped atomic.Bool
	var ranges atomic.Int32
	station, field, srv := stationAndField(t, dropOnce("big.pdf", &dropped, &ranges))
	content := strings.Repeat("polar field manual page. ", 4000)
	write(t, station, "big.pdf", content)

	c := &Client{Station: srv.URL, Dir: field}
	if _, err := c.Sync(context.Background()); err == nil {
		t.Fatal("expected the first sync to fail when the link drops")
	}
	if _, err := os.Stat(filepath.Join(field, "big.pdf")); err == nil {
		t.Fatal("a partial file was renamed into the library")
	}
	part := filepath.Join(field, PartDir, "big.pdf.part")
	st, err := os.Stat(part)
	if err != nil || st.Size() == 0 || st.Size() >= int64(len(content)) {
		t.Fatalf("expected a partial file, got %v (err %v)", st, err)
	}

	res, err := c.Sync(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if ranges.Load() != 1 || !reflect.DeepEqual(res.Resumed, []string{"big.pdf"}) {
		t.Fatalf("second sync did not resume with a Range request (ranges=%d, resumed=%v)", ranges.Load(), res.Resumed)
	}
	if res.Bytes >= int64(len(content)) {
		t.Fatalf("resume re-downloaded everything: %d bytes", res.Bytes)
	}
	if read(t, field, "big.pdf") != content {
		t.Fatal("resumed file differs from the station's")
	}
	if _, err := os.Stat(part); err == nil {
		t.Fatal("part file left behind")
	}
}

func TestSyncDiscardsCorruptPartialFile(t *testing.T) {
	station, field, srv := stationAndField(t, nil)
	write(t, station, "doc.pdf", "the real content of the document")
	os.MkdirAll(filepath.Join(field, PartDir), 0o755)
	// A corrupted partial download: right length prefix, wrong bytes.
	write(t, filepath.Join(field, PartDir), "doc.pdf.part", "XXXXXXXX")

	c := &Client{Station: srv.URL, Dir: field}
	if _, err := c.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	if read(t, field, "doc.pdf") != "the real content of the document" {
		t.Fatal("corrupt part file was not replaced")
	}
}

func TestStationRejectsUnsafeNames(t *testing.T) {
	station, _, srv := stationAndField(t, nil)
	write(t, station, "a.pdf", "x")
	for _, p := range []string{"/files/..%2Fsecret.pdf", "/files/notes.txt", "/files/.hidden.pdf"} {
		resp, err := http.Get(srv.URL + p)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode == http.StatusOK {
			t.Errorf("%s served", p)
		}
	}
	var buf bytes.Buffer
	resp, _ := http.Get(srv.URL + "/files/a.pdf")
	buf.ReadFrom(resp.Body)
	resp.Body.Close()
	if buf.String() != "x" {
		t.Fatal("safe file not served")
	}
}
