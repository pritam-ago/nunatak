// Package answer turns a question into a cited answer or a refusal: the
// evidence gate, query expansion, prompt construction, citation mapping and
// checking, and safety mode.
package answer

import (
	"context"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/pritam-ago/nunatak/internal/index"
	"github.com/pritam-ago/nunatak/internal/llm"
)

// Defaults.
const (
	DefaultTopK       = 5
	DefaultExpandBand = 0.10
)

// Refusal reasons, reported in Response.RefusalReason.
const (
	ReasonGate      = "gate"           // the evidence gate refused; no answer LLM call
	ReasonModel     = "model"          // the model said the sources do not answer it
	ReasonCitations = "citation_check" // the answer failed the citation check
	ReasonEmpty     = "empty_library"  // nothing has been ingested
)

// Citation is one source shown to the user.
type Citation struct {
	Tag  string `json:"tag"`
	Doc  string `json:"doc"`
	Page int    `json:"page"`
	Text string `json:"text"`
}

// Response is the result of one question; it is also the /api/ask reply.
type Response struct {
	Question      string       `json:"question"`
	Answer        string       `json:"answer"`
	Refused       bool         `json:"refused"`
	RefusalReason string       `json:"refusal_reason,omitempty"`
	Safety        bool         `json:"safety"`
	SafetyPassage *Citation    `json:"safety_passage,omitempty"`
	SafetyNote    string       `json:"safety_note,omitempty"`
	Citations     []Citation   `json:"citations"`
	Gate          GateDecision `json:"gate"`
	Rewrites      []string     `json:"rewrites,omitempty"`
	TopScore      float64      `json:"top_score"`
	LatencyMS     int64        `json:"latency_ms"`
}

// Expander rewrites a question into the documents' vocabulary.
type Expander interface {
	Rewrite(ctx context.Context, question string) ([]string, error)
}

// Engine answers questions from the library.
type Engine struct {
	Retriever index.Retriever
	LLM       llm.Chatter
	Gate      Gate
	TopK      int

	// Expander, if set, rewrites borderline questions (top cosine within
	// ExpandBand below Gate.Pass) and retrieves again.
	Expander   Expander
	ExpandBand float64

	// Safety configures safety mode; nil uses the top answer passage.
	Safety *SafetyConfig

	// Ablation switches; all false in normal use.
	NoGate          bool
	NoCitationCheck bool

	Log *log.Logger
}

func (e *Engine) logf(format string, args ...any) {
	if e.Log != nil {
		e.Log.Printf(format, args...)
	} else {
		log.Printf(format, args...)
	}
}

func (e *Engine) topK() int {
	if e.TopK <= 0 {
		return DefaultTopK
	}
	return e.TopK
}

// Retrieve runs retrieval and the gate, expanding borderline questions.
// It makes no answer LLM call (expansion may call the LLM for rewrites).
func (e *Engine) Retrieve(ctx context.Context, question string) (index.Retrieval, GateDecision, []string, error) {
	ret, err := e.Retriever.Retrieve(ctx, index.Query{Text: question, K: e.topK()})
	if err != nil {
		return ret, GateDecision{}, nil, err
	}
	dec := e.Gate.Decide(ret.Signals)
	e.logf("gate: %s pass=%v cos=%.4f bm25/term=%.2f agree=%v q=%q",
		map[bool]string{true: "PASS", false: "refuse"}[dec.Pass], dec.Pass, ret.Signals.TopCosine,
		ret.Signals.BM25Norm, ret.Signals.Agree, question)
	if dec.Pass || e.Expander == nil || len(ret.Results) == 0 || !e.Gate.Borderline(ret.Signals, e.ExpandBand) {
		return ret, dec, nil, nil
	}

	rewrites, err := e.Expander.Rewrite(ctx, question)
	if err != nil {
		e.logf("expand: rewrite failed, keeping original retrieval: %v", err)
		return ret, dec, nil, nil
	}
	if len(rewrites) == 0 {
		return ret, dec, nil, nil
	}
	e.logf("expand: rewrites %q", rewrites)
	ret2, err := e.Retriever.Retrieve(ctx, index.Query{Text: question, Rewrites: rewrites, K: e.topK()})
	if err != nil {
		return ret, dec, nil, err
	}
	dec2 := e.Gate.DecideExpanded(ret2.Signals)
	e.logf("expand: re-gate pass=%v (%s)", dec2.Pass, dec2.Rule)
	return ret2, dec2, rewrites, nil
}

// Ask answers one question. Errors are infrastructure failures (Ollama down,
// timeouts); a question the library cannot answer is a refusal, not an error.
func (e *Engine) Ask(ctx context.Context, question string) (Response, error) {
	start := time.Now()
	question = strings.TrimSpace(question)
	resp := Response{Question: question, Safety: IsSafety(question), Citations: []Citation{}}
	finish := func() Response {
		resp.LatencyMS = time.Since(start).Milliseconds()
		return resp
	}
	refuse := func(reason string) Response {
		resp.Answer = RefusalText
		resp.Refused = true
		resp.RefusalReason = reason
		resp.Citations = []Citation{}
		return finish()
	}

	ret, dec, rewrites, err := e.Retrieve(ctx, question)
	if err != nil {
		return Response{}, err
	}
	resp.Gate, resp.Rewrites, resp.TopScore = dec, rewrites, ret.Signals.TopCosine

	if resp.Safety {
		if err := e.safety(ctx, question, ret, &resp); err != nil {
			return Response{}, err
		}
	}

	if len(ret.Results) == 0 {
		return refuse(ReasonEmpty), nil
	}
	// Evidence gate: no answer LLM call when the library has no good match.
	if !dec.Pass && !e.NoGate {
		return refuse(ReasonGate), nil
	}

	raw, err := e.LLM.Chat(ctx, SystemPrompt, BuildUserPrompt(question, ret.Results))
	if err != nil {
		return Response{}, fmt.Errorf("generate answer: %w", err)
	}

	check := CheckCitations(raw, len(ret.Results))
	if IsRefusal(raw) {
		e.logf("model: refused")
		return refuse(ReasonModel), nil
	}
	if !check.Valid && !e.NoCitationCheck {
		e.logf("citation check: rejected answer (%s): %q", check.Reason, raw)
		return refuse(ReasonCitations), nil
	}

	resp.Answer = raw
	resp.Citations = MapCitations(check.Cited, ret.Results)
	return finish(), nil
}

// MapCitations turns cited source numbers back into doc, page and text.
func MapCitations(cited []int, results []index.Result) []Citation {
	out := make([]Citation, 0, len(cited))
	for _, n := range cited {
		if n < 1 || n > len(results) {
			continue
		}
		c := results[n-1].Chunk
		out = append(out, Citation{Tag: Tag(n), Doc: c.Doc, Page: c.Page, Text: c.Text})
	}
	return out
}
