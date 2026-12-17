package ingest

import (
	"strings"
	"testing"
)

func TestNormalize(t *testing.T) {
	in := "Article\n1\n:\n\x1fThe High   Contracting Parties ( see map ) .\r\n\r\nSecond paragraph"
	got := Normalize(in)
	want := "Article 1: The High Contracting Parties (see map).\n\nSecond paragraph"
	if got != want {
		t.Fatalf("Normalize:\n got %q\nwant %q", got, want)
	}
}

func TestSplitTextShortTextIsOneChunk(t *testing.T) {
	got := SplitText("One sentence. Another one.", 800, 150)
	if len(got) != 1 || got[0] != "One sentence. Another one." {
		t.Fatalf("got %q", got)
	}
}

func TestSplitTextEmpty(t *testing.T) {
	if got := SplitText("  \n\n ", 800, 150); got != nil {
		t.Fatalf("want nil, got %q", got)
	}
}

func makeSentences(n int) string {
	var b strings.Builder
	for i := 0; i < n; i++ {
		b.WriteString("This is sentence number ")
		b.WriteString(strings.Repeat("x", i%7+1))
		b.WriteString(" about polar safety rules. ")
	}
	return b.String()
}

func TestSplitTextRespectsSizeAndSentences(t *testing.T) {
	text := makeSentences(60)
	chunks := SplitText(text, 800, 150)
	if len(chunks) < 3 {
		t.Fatalf("expected several chunks, got %d", len(chunks))
	}
	for i, c := range chunks {
		if len(c) > 800 {
			t.Errorf("chunk %d has %d chars, over 800", i, len(c))
		}
		if !strings.HasPrefix(c, "This is sentence") {
			t.Errorf("chunk %d does not start on a sentence: %q", i, c[:30])
		}
		if !strings.HasSuffix(c, ".") {
			t.Errorf("chunk %d does not end on a sentence: %q", i, c[len(c)-30:])
		}
	}
}

func TestSplitTextOverlap(t *testing.T) {
	chunks := SplitText(makeSentences(60), 800, 150)
	for i := 1; i < len(chunks); i++ {
		prev := chunks[i-1]
		// Each chunk starts with whole sentences taken from the last 150
		// characters of the previous chunk.
		first := chunks[i][:strings.Index(chunks[i], ".")+1]
		tail := prev
		if len(tail) > 150 {
			tail = tail[len(tail)-150:]
		}
		if !strings.Contains(tail, first) {
			t.Errorf("chunk %d does not overlap previous chunk: starts %q", i, first)
		}
	}
}

func TestSplitTextCoversAllText(t *testing.T) {
	text := makeSentences(40)
	chunks := SplitText(text, 300, 80)
	joined := strings.Join(chunks, " ")
	for _, s := range sentences(Normalize(text)) {
		if !strings.Contains(joined, s) {
			t.Fatalf("sentence lost: %q", s)
		}
	}
}

func TestSplitTextLongSentenceSplitsOnWords(t *testing.T) {
	text := strings.Repeat("word ", 500) // 2500 chars, no sentence end
	chunks := SplitText(text, 800, 150)
	if len(chunks) < 4 {
		t.Fatalf("expected at least 4 chunks, got %d", len(chunks))
	}
	for i, c := range chunks {
		if len(c) > 800 {
			t.Errorf("chunk %d has %d chars", i, len(c))
		}
		for _, w := range strings.Fields(c) {
			if w != "word" {
				t.Fatalf("chunk %d cut a word: %q", i, w)
			}
		}
	}
}

func TestSplitTextParagraphBoundary(t *testing.T) {
	text := "First paragraph without a full stop\n\nSecond paragraph"
	chunks := SplitText(text, 40, 0)
	if len(chunks) != 2 || chunks[0] != "First paragraph without a full stop" {
		t.Fatalf("got %q", chunks)
	}
}

func TestChunkPagesKeepsDocAndPage(t *testing.T) {
	pages := []Page{{Number: 3, Text: "Hello there."}, {Number: 4, Text: makeSentences(40)}}
	chunks := ChunkPages("antarctic-treaty", pages, 800, 150)
	if chunks[0].ChunkID != "antarctic-treaty#p3#c1" || chunks[0].Page != 3 || chunks[0].Doc != "antarctic-treaty" {
		t.Fatalf("bad first chunk: %+v", chunks[0])
	}
	last := chunks[len(chunks)-1]
	if last.Page != 4 || !strings.HasPrefix(last.ChunkID, "antarctic-treaty#p4#c") {
		t.Fatalf("bad last chunk: %+v", last)
	}
}

func TestDocName(t *testing.T) {
	if got := DocName("library/antarctic-treaty.pdf"); got != "antarctic-treaty" {
		t.Fatalf("got %q", got)
	}
}
