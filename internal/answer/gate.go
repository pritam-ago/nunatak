package answer

import (
	"fmt"

	"github.com/pritam-ago/nunatak/internal/index"
)

// Gate decides from retrieval signals alone whether the library can answer
// a question. It uses three rules, checked in order:
//
//  1. top cosine >= Pass                      → pass (strong semantic match)
//  2. top cosine <  Floor                     → refuse (clearly off-topic)
//  3. in between: pass only if the top vector passage is also in the BM25
//     top 10 (the two methods agree) AND the BM25 top score per query term
//     is at least MinBM25 (the question's words really occur there).
//
// The defaults were picked with `nunatak tune`; see the README.
type Gate struct {
	Floor   float64 `json:"floor"`
	Pass    float64 `json:"pass"`
	MinBM25 float64 `json:"min_bm25"`
}

// DefaultGate holds the tuned defaults.
var DefaultGate = Gate{Floor: 0.60, Pass: 0.70, MinBM25: 1.0}

// GateDecision is the gate's verdict with a human-readable reason.
type GateDecision struct {
	Pass    bool          `json:"pass"`
	Rule    string        `json:"rule"`
	Signals index.Signals `json:"signals"`
}

// Decide applies the gate to retrieval signals.
func (g Gate) Decide(s index.Signals) GateDecision {
	d := GateDecision{Signals: s}
	switch {
	case s.TopCosine >= g.Pass:
		d.Pass = true
		d.Rule = fmt.Sprintf("cosine %.3f ≥ pass %.2f", s.TopCosine, g.Pass)
	case s.TopCosine < g.Floor:
		d.Rule = fmt.Sprintf("cosine %.3f < floor %.2f (off-topic)", s.TopCosine, g.Floor)
	case s.Agree && s.BM25Norm >= g.MinBM25:
		d.Pass = true
		d.Rule = fmt.Sprintf("cosine %.3f in band, lists agree, bm25/term %.2f ≥ %.2f", s.TopCosine, s.BM25Norm, g.MinBM25)
	case !s.Agree:
		d.Rule = fmt.Sprintf("cosine %.3f in band, but vector and BM25 lists disagree", s.TopCosine)
	default:
		d.Rule = fmt.Sprintf("cosine %.3f in band, but bm25/term %.2f < %.2f", s.TopCosine, s.BM25Norm, g.MinBM25)
	}
	return d
}

// DecideExpanded re-gates after query expansion. Rewrites inject the
// documents' formal vocabulary, which inflates cosine even for questions
// the library cannot answer, so cosine alone never passes an expanded
// query: it must clear the floor AND the vector and BM25 lists must agree
// with BM25/term >= MinBM25 (the rewritten words really occur there).
func (g Gate) DecideExpanded(s index.Signals) GateDecision {
	d := GateDecision{Signals: s}
	switch {
	case s.TopCosine < g.Floor:
		d.Rule = fmt.Sprintf("expanded: cosine %.3f < floor %.2f", s.TopCosine, g.Floor)
	case s.Agree && s.BM25Norm >= g.MinBM25:
		d.Pass = true
		d.Rule = fmt.Sprintf("expanded: cosine %.3f, lists agree, bm25/term %.2f ≥ %.2f", s.TopCosine, s.BM25Norm, g.MinBM25)
	case !s.Agree:
		d.Rule = fmt.Sprintf("expanded: cosine %.3f, but vector and BM25 lists disagree", s.TopCosine)
	default:
		d.Rule = fmt.Sprintf("expanded: cosine %.3f, but bm25/term %.2f < %.2f", s.TopCosine, s.BM25Norm, g.MinBM25)
	}
	return d
}

// Borderline reports whether a refused question is close enough to the
// pass threshold to be worth rewriting: within band below Pass and never
// below Floor.
func (g Gate) Borderline(s index.Signals, band float64) bool {
	return s.TopCosine < g.Pass && s.TopCosine >= g.Pass-band && s.TopCosine >= g.Floor
}
