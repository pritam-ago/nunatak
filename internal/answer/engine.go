// Package answer turns a question into a cited answer or a refusal: the
// evidence gate, prompt construction, citation mapping and checking, and
// safety mode.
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
	DefaultMinScore = 0.55
	DefaultTopK     = 5
)

// Refusal reasons, reported in Response.RefusalReason.
const (
	ReasonGate      = "gate"           // best cosine below the threshold; no LLM call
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
	Question      string     `json:"question"`
	Answer        string     `json:"answer"`
	Refused       bool       `json:"refused"`
	RefusalReason string     `json:"refusal_reason,omitempty"`
	Safety        bool       `json:"safety"`
	SafetyPassage *Citation  `json:"safety_passage,omitempty"`
	Citations     []Citation `json:"citations"`
	TopScore      float64    `json:"top_score"`
	LatencyMS     int64      `json:"latency_ms"`
}

// Engine answers questions from the library.
type Engine struct {
	Retriever index.Retriever
	LLM       llm.Chatter
	MinScore  float64
	TopK      int
	Log       *log.Logger
}

func (e *Engine) logf(format string, args ...any) {
	if e.Log != nil {
		e.Log.Printf(format, args...)
	} else {
		log.Printf(format, args...)
	}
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

	k := e.TopK
	if k <= 0 {
		k = DefaultTopK
	}
	ret, err := e.Retriever.Retrieve(ctx, question, k)
	if err != nil {
		return Response{}, err
	}
	resp.TopScore = ret.TopCosine
	e.logf("query top_score=%.4f min_score=%.2f safety=%v q=%q", ret.TopCosine, e.MinScore, resp.Safety, question)

	if len(ret.Results) == 0 {
		return refuse(ReasonEmpty), nil
	}
	// Evidence gate: no LLM call when nothing in the library is close enough.
	if ret.TopCosine < e.MinScore {
		e.logf("gate: refused (top_score %.4f < %.2f)", ret.TopCosine, e.MinScore)
		return refuse(ReasonGate), nil
	}

	raw, err := e.LLM.Chat(ctx, SystemPrompt, BuildUserPrompt(question, ret.Results))
	if err != nil {
		return Response{}, fmt.Errorf("generate answer: %w", err)
	}

	check := CheckCitations(raw, len(ret.Results))
	if IsRefusal(raw) && !check.Valid {
		e.logf("model: refused")
		return refuse(ReasonModel), nil
	}
	if !check.Valid {
		e.logf("citation check: rejected answer (%s): %q", check.Reason, raw)
		return refuse(ReasonCitations), nil
	}

	resp.Answer = raw
	resp.Citations = MapCitations(check.Cited, ret.Results)
	// Safety mode quotes the top passage word for word, but only once the
	// answer has passed the checks: a refused question has no relevant
	// passage, and showing an unrelated one as "emergency steps" would mislead.
	if resp.Safety {
		top := ret.Results[0].Chunk
		resp.SafetyPassage = &Citation{Tag: Tag(1), Doc: top.Doc, Page: top.Page, Text: top.Text}
	}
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
