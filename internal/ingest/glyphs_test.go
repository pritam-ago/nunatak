package ingest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGlyphText(t *testing.T) {
	cases := map[string]string{
		"f_f_i": "ffi", "f_i": "fi", "f_l": "fl", "f_f_l": "ffl", "f_t": "ft", "T_h": "Th",
		"a.sc": "a", "zero.lf": "0", "one.lf": "1", "uni00E9": "é", "fi": "fi", "notaglyph": "",
	}
	for in, want := range cases {
		if got := GlyphText(in); got != want {
			t.Errorf("GlyphText(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestReplaceControlsAligned(t *testing.T) {
	// Two fonts reuse code 0x1d: "fi" in body text, "e" (small caps) in a heading.
	text := "ARTICL\x1d\nrati\x1dcation \x1fe end"
	got := replaceControls(text, []string{"e", "fi", "Th"}, nil)
	if got != "ARTICLe\nratification The end" {
		t.Fatalf("got %q", got)
	}
}

func TestReplaceControlsFallback(t *testing.T) {
	// Counts differ: use the per-code fallback; unknown codes are dropped.
	got := replaceControls("rati\x1dcation \x1fe \x01", []string{"fi"}, map[rune]string{0x1d: "fi", 0x1f: "Th"})
	if got != "ratification The " {
		t.Fatalf("got %q", got)
	}
}

// TestLigaturesInRealPDF runs when the starter library is present.
func TestLigaturesInRealPDF(t *testing.T) {
	path := filepath.Join("..", "..", "library", "antarctic-treaty.pdf")
	if _, err := os.Stat(path); err != nil {
		t.Skip("library/antarctic-treaty.pdf not present (run scripts/fetch-library)")
	}
	pages, err := ExtractPages(path)
	if err != nil {
		t.Fatal(err)
	}
	var all strings.Builder
	for _, p := range pages {
		all.WriteString(p.Text)
	}
	text := all.String()
	for _, want := range []string{"ratification", "scientific", "The present Treaty"} {
		if !strings.Contains(text, want) {
			t.Errorf("expected %q in extracted text", want)
		}
	}
	if hasFixable(text) {
		t.Error("control characters remain in extracted text")
	}
}
