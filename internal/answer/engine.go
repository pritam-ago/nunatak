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
	// DocTitle is a readable document title (the server fills it from the
	// library manifest); it falls back to Doc.
	DocTitle string `json:"doc_title,omitempty"`
	// Score is the passage's cosine similarity to the question.
	Score float64 `json:"score"`
}

// Stage is one step of the answer pipeline, for the UI's trace.
type Stage struct {
	Name   string  `json:"name"`             // search, expand, gate, safety, llm, citation_check
	MS     float64 `json:"ms"`               // wall time in milliseconds
	Status string  `json:"status"`           // ok, pass, fail, skipped, refused
	Detail string  `json:"detail,omitempty"` // e.g. "0.53 < 0.58"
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

	// GateThreshold is the cosine at or above which the gate passes on
	// semantics alone; GateFloor is the cosine below which it always refuses.
	GateThreshold float64 `json:"gate_threshold"`
	GateFloor     float64 `json:"gate_floor"`
	// Stages is the pipeline trace with timings.
	Stages []Stage `json:"stages"`
	// Nearest holds, for refusals, the closest passages found (not used).
	Nearest []Citation `json:"nearest,omitempty"`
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
	ret, dec, rewrites, _, err := e.retrieveTimed(ctx, question)
	return ret, dec, rewrites, err
}

// retrieveTimed is Retrieve plus the time spent in each step.
type retrieveTimes struct {
	search, expand, gate time.Duration
	expanded             bool
}

func (e *Engine) retrieveTimed(ctx context.Context, question string) (index.Retrieval, GateDecision, []string, retrieveTimes, error) {
	var t retrieveTimes
	t0 := time.Now()
	ret, err := e.Retriever.Retrieve(ctx, index.Query{Text: question, K: e.topK()})
	t.search = time.Since(t0)
	if err != nil {
		return ret, GateDecision{}, nil, t, err
	}
	t1 := time.Now()
	dec := e.Gate.Decide(ret.Signals)
	t.gate = time.Since(t1)
	e.logf("gate: %s pass=%v cos=%.4f bm25/term=%.2f agree=%v q=%q",
		map[bool]string{true: "PASS", false: "refuse"}[dec.Pass], dec.Pass, ret.Signals.TopCosine,
		ret.Signals.BM25Norm, ret.Signals.Agree, question)
	if dec.Pass || e.Expander == nil || len(ret.Results) == 0 || !e.Gate.Borderline(ret.Signals, e.ExpandBand) {
		return ret, dec, nil, t, nil
	}

	t.expanded = true
	t2 := time.Now()
	rewrites, err := e.Expander.Rewrite(ctx, question)
	if err != nil {
		e.logf("expand: rewrite failed, keeping original retrieval: %v", err)
		t.expand = time.Since(t2)
		return ret, dec, nil, t, nil
	}
	if len(rewrites) == 0 {
		t.expand = time.Since(t2)
		return ret, dec, nil, t, nil
	}
	e.logf("expand: rewrites %q", rewrites)
	ret2, err := e.Retriever.Retrieve(ctx, index.Query{Text: question, Rewrites: rewrites, K: e.topK()})
	if err != nil {
		t.expand = time.Since(t2)
		return ret, dec, nil, t, err
	}
	dec2 := e.Gate.DecideExpanded(ret2.Signals)
	e.logf("expand: re-gate pass=%v (%s)", dec2.Pass, dec2.Rule)
	t.expand = time.Since(t2)
	return ret2, dec2, rewrites, t, nil
}

func ms(d time.Duration) float64 { return float64(d.Microseconds()) / 1000 }

// gateDetail explains a gate decision in one short line for the trace.
func gateDetail(d GateDecision, g Gate) string {
	c := d.Signals.TopCosine
	switch {
	case c >= g.Pass:
		return fmt.Sprintf("%.2f ≥ %.2f", c, g.Pass)
	case c < g.Floor:
		return fmt.Sprintf("%.2f < %.2f", c, g.Floor)
	case d.Pass:
		return fmt.Sprintf("%.2f, lists agree", c)
	default:
		return fmt.Sprintf("%.2f, weak lexical match", c)
	}
}

// nearest turns the top retrieved passages into citations with scores.
func nearest(results []index.Result, n int) []Citation {
	var out []Citation
	for i, r := range results {
		if i == n {
			break
		}
		c := r.Chunk
		out = append(out, Citation{Tag: Tag(i + 1), Doc: c.Doc, DocTitle: c.Doc, Page: c.Page, Text: c.Text, Score: r.Cosine})
	}
	return out
}

// Ask answers one question. Errors are infrastructure failures (Ollama down,
// timeouts); a question the library cannot answer is a refusal, not an error.
func (e *Engine) Ask(ctx context.Context, question string) (Response, error) {
	start := time.Now()
	question = strings.TrimSpace(question)
	resp := Response{Question: question, Safety: IsSafety(question), Citations: []Citation{},
		GateThreshold: e.Gate.Pass, GateFloor: e.Gate.Floor, Stages: []Stage{}}
	stage := func(name string, d time.Duration, status, detail string) {
		resp.Stages = append(resp.Stages, Stage{Name: name, MS: ms(d), Status: status, Detail: detail})
	}
	finish := func() Response {
		resp.LatencyMS = time.Since(start).Milliseconds()
		return resp
	}
	var ret index.Retrieval
	refuse := func(reason string) Response {
		resp.Answer = RefusalText
		resp.Refused = true
		resp.RefusalReason = reason
		resp.Citations = []Citation{}
		resp.Nearest = nearest(ret.Results, 3)
		return finish()
	}

	ret, dec, rewrites, times, err := e.retrieveTimed(ctx, question)
	if err != nil {
		return Response{}, err
	}
	resp.Gate, resp.Rewrites, resp.TopScore = dec, rewrites, ret.Signals.TopCosine
	stage("search", times.search, "ok", fmt.Sprintf("%d passages", len(ret.Results)))
	if times.expanded {
		stage("expand", times.expand, "ok", fmt.Sprintf("%d rewrites", len(rewrites)))
	}
	gateStatus := map[bool]string{true: "pass", false: "fail"}[dec.Pass]
	if e.NoGate {
		gateStatus = "skipped"
	}
	stage("gate", times.gate, gateStatus, gateDetail(dec, e.Gate))

	if resp.Safety {
		t := time.Now()
		if err := e.safety(ctx, question, ret, &resp); err != nil {
			return Response{}, err
		}
		stage("safety", time.Since(t), map[bool]string{true: "pass", false: "fail"}[resp.SafetyPassage != nil], "")
	}

	if len(ret.Results) == 0 {
		stage("llm", 0, "skipped", "empty library")
		stage("citation_check", 0, "skipped", "")
		return refuse(ReasonEmpty), nil
	}
	// Evidence gate: no answer LLM call when the library has no good match.
	if !dec.Pass && !e.NoGate {
		stage("llm", 0, "skipped", "below gate")
		stage("citation_check", 0, "skipped", "")
		return refuse(ReasonGate), nil
	}

	t := time.Now()
	raw, err := e.LLM.Chat(ctx, SystemPrompt, BuildUserPrompt(question, ret.Results))
	if err != nil {
		return Response{}, fmt.Errorf("generate answer: %w", err)
	}
	llmTime := time.Since(t)

	t = time.Now()
	check := CheckCitations(raw, len(ret.Results))
	if IsRefusal(raw) {
		e.logf("model: refused")
		stage("llm", llmTime, "refused", "model found no answer")
		stage("citation_check", time.Since(t), "skipped", "")
		return refuse(ReasonModel), nil
	}
	stage("llm", llmTime, "ok", "")
	if !check.Valid && !e.NoCitationCheck {
		e.logf("citation check: rejected answer (%s): %q", check.Reason, raw)
		stage("citation_check", time.Since(t), "fail", check.Reason)
		return refuse(ReasonCitations), nil
	}
	cs := map[bool]string{true: "skipped", false: "pass"}[e.NoCitationCheck]
	stage("citation_check", time.Since(t), cs, fmt.Sprintf("%d cited", len(check.Cited)))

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
		out = append(out, Citation{Tag: Tag(n), Doc: c.Doc, DocTitle: c.Doc, Page: c.Page, Text: c.Text, Score: results[n-1].Cosine})
	}
	return out
}
