package answer

import (
	"context"
	"regexp"
	"sync"

	"github.com/pritam-ago/nunatak/internal/index"
)

// safetyPattern matches questions about emergencies. Stems catch plurals and
// verb forms ("injured", "bleeding", "avalanches").
var safetyPattern = regexp.MustCompile(`(?i)\b(` +
	`frostbit\w*|hypotherm\w*|injur\w*|fires?|emergenc\w*|avalanche\w*|crevasse\w*|` +
	`bleed\w*|unconscious\w*|co poisoning|carbon monoxide)\b`)

// IsSafety reports whether a question should trigger safety mode.
func IsSafety(question string) bool {
	return safetyPattern.MatchString(question)
}

// NoProcedureNote is shown in the safety box when no safety document has a
// passage that passes the gate on its own.
const NoProcedureNote = "No emergency procedure for this in the library."

// SafetyConfig lists the documents tagged "safety" in library/manifest.json.
// Set may be called while questions are answered (after a sync).
type SafetyConfig struct {
	mu   sync.RWMutex
	Docs map[string]bool
}

// Set replaces the safety documents.
func (s *SafetyConfig) Set(docs map[string]bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Docs = docs
}

func (s *SafetyConfig) snapshot() map[string]bool {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.Docs
}

// safety fills the safety box: the best passage from safety-tagged
// documents, quoted word for word, but only if that passage passes the gate
// on its own. Otherwise it sets the "no procedure" note.
func (e *Engine) safety(ctx context.Context, question string, _ index.Retrieval, resp *Response) error {
	docs := e.Safety.snapshot()
	if len(docs) == 0 {
		resp.SafetyNote = NoProcedureNote
		e.logf("safety: no documents tagged safety")
		return nil
	}
	ret, err := e.Retriever.Retrieve(ctx, index.Query{
		Text:   question,
		K:      5,
		Filter: func(c index.Chunk) bool { return docs[c.Doc] },
	})
	if err != nil {
		return err
	}
	dec := e.Gate.Decide(ret.Signals)
	e.logf("safety: pass=%v (%s)", dec.Pass, dec.Rule)
	if !dec.Pass || len(ret.Results) == 0 {
		resp.SafetyNote = NoProcedureNote
		return nil
	}
	// Quote the passage closest in meaning (highest cosine), not the fused
	// top: BM25 can rank a passage first on one common word ("treat").
	best := ret.Results[0]
	for _, r := range ret.Results[1:] {
		if r.Cosine > best.Cosine {
			best = r
		}
	}
	c := best.Chunk
	resp.SafetyPassage = &Citation{Tag: "safety", Doc: c.Doc, Page: c.Page, Text: c.Text}
	return nil
}
