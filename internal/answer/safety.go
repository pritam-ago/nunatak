package answer

import (
	"context"
	"regexp"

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
type SafetyConfig struct {
	Docs map[string]bool
}

// safety fills the safety box: the best passage from safety-tagged
// documents, quoted word for word, but only if that passage passes the gate
// on its own. Otherwise it sets the "no procedure" note.
func (e *Engine) safety(ctx context.Context, question string, _ index.Retrieval, resp *Response) error {
	if e.Safety == nil || len(e.Safety.Docs) == 0 {
		resp.SafetyNote = NoProcedureNote
		e.logf("safety: no documents tagged safety")
		return nil
	}
	docs := e.Safety.Docs
	ret, err := e.Retriever.Retrieve(ctx, index.Query{
		Text:   question,
		K:      1,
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
	c := ret.Results[0].Chunk
	resp.SafetyPassage = &Citation{Tag: "safety", Doc: c.Doc, Page: c.Page, Text: c.Text}
	return nil
}
