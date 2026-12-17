package ingest

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/pritam-ago/nunatak/internal/index"
)

// Default chunking parameters, in characters.
const (
	DefaultChunkSize    = 800
	DefaultChunkOverlap = 150
)

var (
	spaceBeforePunct = regexp.MustCompile(`\s+([.,;:!?)\]])`)
	spaceAfterOpen   = regexp.MustCompile(`([(\[])\s+`)
	paraBreak        = regexp.MustCompile(`\n[ \t]*\n`)
	anySpace         = regexp.MustCompile(`\s+`)
)

// Normalize cleans extracted PDF text. Paragraph breaks (blank lines) become
// "\n\n"; every other run of whitespace becomes one space.
func Normalize(text string) string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	text = strings.ReplaceAll(text, "\u00a0", " ")
	// Some PDF fonts emit control characters for ligatures such as "fi" or
	// "Th"; drop them along with invalid UTF-8.
	text = strings.Map(func(r rune) rune {
		if (r < 0x20 && r != '\n' && r != '\t') || r == 0x7f || r == utf8.RuneError {
			return -1
		}
		return r
	}, text)
	paras := paraBreak.Split(text, -1)
	out := make([]string, 0, len(paras))
	for _, p := range paras {
		p = anySpace.ReplaceAllString(p, " ")
		p = spaceBeforePunct.ReplaceAllString(p, "$1")
		p = spaceAfterOpen.ReplaceAllString(p, "$1")
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, "\n\n")
}

// ChunkPages chunks the pages of one document. Chunk IDs are
// "<doc>#p<page>#c<n>", n counting from 1 within the page.
func ChunkPages(doc string, pages []Page, size, overlap int) []index.Chunk {
	var out []index.Chunk
	for _, p := range pages {
		for i, text := range SplitText(p.Text, size, overlap) {
			out = append(out, index.Chunk{
				ChunkID: fmt.Sprintf("%s#p%d#c%d", doc, p.Number, i+1),
				Doc:     doc,
				Page:    p.Number,
				Text:    text,
			})
		}
	}
	return out
}

// SplitText splits text into chunks of at most size characters (bytes),
// cutting on sentence and paragraph boundaries where possible. Each chunk
// after the first starts with up to overlap characters from the end of the
// previous chunk, again cut on a sentence or word boundary.
func SplitText(text string, size, overlap int) []string {
	if size <= 0 {
		size = DefaultChunkSize
	}
	if overlap < 0 || overlap >= size {
		overlap = 0
	}
	text = Normalize(text)
	if text == "" {
		return nil
	}
	segs := segments(text, size)

	var chunks []string
	var cur []string
	curLen := 0
	fresh := false // cur holds at least one segment not yet emitted
	for i := 0; i < len(segs); {
		s := segs[i]
		add := len(s)
		if curLen > 0 {
			add++ // joining space
		}
		if curLen > 0 && curLen+add > size {
			if fresh {
				chunks = append(chunks, strings.Join(cur, " "))
			}
			cur = overlapTail(cur, overlap)
			curLen = joinedLen(cur)
			fresh = false
			if curLen > 0 && curLen+1+len(s) > size {
				cur, curLen = nil, 0 // overlap would leave no room
			}
			continue
		}
		cur = append(cur, s)
		curLen += add
		fresh = true
		i++
	}
	if fresh {
		chunks = append(chunks, strings.Join(cur, " "))
	}
	return chunks
}

// segments splits text into sentences and paragraphs, then splits any
// segment longer than size on word boundaries.
func segments(text string, size int) []string {
	var out []string
	for _, para := range strings.Split(text, "\n\n") {
		for _, sent := range sentences(para) {
			if len(sent) <= size {
				out = append(out, sent)
				continue
			}
			out = append(out, splitWords(sent, size)...)
		}
	}
	return out
}

// sentences cuts after '.', '!', '?' or ';' when followed by a space.
func sentences(p string) []string {
	var out []string
	start := 0
	for i := 0; i < len(p)-1; i++ {
		switch p[i] {
		case '.', '!', '?', ';':
			if p[i+1] == ' ' {
				if s := strings.TrimSpace(p[start : i+1]); s != "" {
					out = append(out, s)
				}
				start = i + 1
			}
		}
	}
	if s := strings.TrimSpace(p[start:]); s != "" {
		out = append(out, s)
	}
	return out
}

// splitWords packs words into pieces of at most size bytes. A single word
// longer than size is cut at a rune boundary.
func splitWords(s string, size int) []string {
	var out []string
	var b strings.Builder
	for _, w := range strings.Fields(s) {
		for len(w) > size {
			if b.Len() > 0 {
				out = append(out, b.String())
				b.Reset()
			}
			cut := runeCut(w, size)
			out = append(out, w[:cut])
			w = w[cut:]
		}
		if b.Len() > 0 && b.Len()+1+len(w) > size {
			out = append(out, b.String())
			b.Reset()
		}
		if b.Len() > 0 {
			b.WriteByte(' ')
		}
		b.WriteString(w)
	}
	if b.Len() > 0 {
		out = append(out, b.String())
	}
	return out
}

// runeCut returns the largest index <= n that is a rune boundary in s.
func runeCut(s string, n int) int {
	for n > 0 && n < len(s) && !isRuneStart(s[n]) {
		n--
	}
	if n == 0 {
		return len(s)
	}
	return n
}

func isRuneStart(b byte) bool { return b&0xC0 != 0x80 }

// overlapTail returns the trailing segments of cur whose joined length fits
// in overlap. If even the last segment is too long, it returns the tail of
// that segment trimmed to start on a word.
func overlapTail(cur []string, overlap int) []string {
	if overlap <= 0 || len(cur) == 0 {
		return nil
	}
	n := 0
	start := len(cur)
	for start > 0 {
		add := len(cur[start-1])
		if n > 0 {
			add++
		}
		if n+add > overlap {
			break
		}
		n += add
		start--
	}
	if start < len(cur) {
		return append([]string(nil), cur[start:]...)
	}
	last := cur[len(cur)-1]
	tail := last[len(last)-overlap:]
	for i, r := range tail {
		if unicode.IsSpace(r) {
			tail = strings.TrimSpace(tail[i:])
			if tail == "" {
				return nil
			}
			return []string{tail}
		}
	}
	return nil // no word boundary inside the tail
}

func joinedLen(parts []string) int {
	if len(parts) == 0 {
		return 0
	}
	n := len(parts) - 1
	for _, p := range parts {
		n += len(p)
	}
	return n
}
