// Package eval scores the answer engine against a file of questions with
// known answers (doc + page) or known refusals.
package eval

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/pritam-ago/nunatak/internal/answer"
)

// PageTolerance is how far a cited page may be from the expected page.
const PageTolerance = 1

// Question is one eval case.
type Question struct {
	Q      string `json:"q"`
	Expect string `json:"expect"` // "answer" or "refuse"
	Doc    string `json:"doc,omitempty"`
	Page   int    `json:"page,omitempty"`
	// Also lists further pages the answer must cite (cross-document questions).
	Also []Ref `json:"also,omitempty"`
	// Alt lists other pages that answer the question as well as Doc/Page.
	Alt []Ref `json:"alt,omitempty"`
}

// Asker answers a question; *answer.Engine implements it.
type Asker interface {
	Ask(ctx context.Context, question string) (answer.Response, error)
}

// Outcome is the result of one case.
type Outcome struct {
	Question
	Resp    answer.Response
	Err     error
	Correct bool
	Detail  string
}

// Report summarises a run.
type Report struct {
	When              time.Time
	Outcomes          []Outcome
	Answerable        int
	AnswerableCorrect int
	Refuse            int
	RefuseCorrect     int
	AvgLatencyMS      float64
	CitCorrect        int // citations pointing at an expected page
	CitTotal          int // citations in answers to answerable questions
}

// Load reads and validates a questions file.
func Load(path string) ([]Question, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var qs []Question
	if err := json.Unmarshal(data, &qs); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	for i, q := range qs {
		switch {
		case strings.TrimSpace(q.Q) == "":
			return nil, fmt.Errorf("%s: question %d has no \"q\"", path, i+1)
		case q.Expect == "answer" && (q.Doc == "" || q.Page < 1):
			return nil, fmt.Errorf("%s: question %d expects an answer but has no doc/page", path, i+1)
		case q.Expect != "answer" && q.Expect != "refuse":
			return nil, fmt.Errorf("%s: question %d: expect must be \"answer\" or \"refuse\"", path, i+1)
		}
	}
	return qs, nil
}

// Score judges one response against its question.
func Score(q Question, r answer.Response) (bool, string) {
	if q.Expect == "refuse" {
		if r.Refused {
			return true, "refused (" + r.RefusalReason + ")"
		}
		return false, "answered instead of refusing"
	}
	if r.Refused {
		return false, "refused (" + r.RefusalReason + ")"
	}
	var cited []string
	for _, c := range r.Citations {
		cited = append(cited, fmt.Sprintf("%s p.%d", c.Doc, c.Page))
	}
	for _, g := range q.Groups() {
		if !citesGroup(r.Citations, g) {
			return false, fmt.Sprintf("missing %s p.%d; cited %s", g[0].Doc, g[0].Page, strings.Join(cited, ", "))
		}
	}
	return true, "cited " + strings.Join(cited, ", ")
}

// Ref is an expected document and page.
type Ref struct {
	Doc  string `json:"doc"`
	Page int    `json:"page"`
}

// Groups lists what an answer must cite: one group per required source.
// The first group is Doc/Page or any of Alt; each Also entry is a group.
// An answer is correct if it cites at least one reference in every group.
func (q Question) Groups() [][]Ref {
	var gs [][]Ref
	if q.Doc != "" {
		gs = append(gs, append([]Ref{{Doc: q.Doc, Page: q.Page}}, q.Alt...))
	}
	for _, a := range q.Also {
		gs = append(gs, []Ref{a})
	}
	return gs
}

// Refs lists every acceptable reference.
func (q Question) Refs() []Ref {
	var out []Ref
	for _, g := range q.Groups() {
		out = append(out, g...)
	}
	return out
}

func citesGroup(cs []answer.Citation, g []Ref) bool {
	for _, ref := range g {
		if citesRef(cs, ref) {
			return true
		}
	}
	return false
}

func citesRef(cs []answer.Citation, ref Ref) bool {
	for _, c := range cs {
		if matches(c.Doc, c.Page, ref) {
			return true
		}
	}
	return false
}

func matches(doc string, page int, ref Ref) bool {
	return strings.EqualFold(doc, ref.Doc) && abs(page-ref.Page) <= PageTolerance
}

// CitationAccuracy is the share of an answer's citations that point at an
// expected page (±1). Refusals and refusal questions have no score.
func CitationAccuracy(q Question, r answer.Response) (correct, total int) {
	if q.Expect != "answer" || r.Refused {
		return 0, 0
	}
	for _, c := range r.Citations {
		total++
		for _, ref := range q.Refs() {
			if matches(c.Doc, c.Page, ref) {
				correct++
				break
			}
		}
	}
	return correct, total
}

// Run asks every question in order.
func Run(ctx context.Context, a Asker, qs []Question, progress func(i int, o Outcome)) Report {
	rep := Report{When: time.Now()}
	var total int64
	var timed int
	for i, q := range qs {
		o := Outcome{Question: q}
		o.Resp, o.Err = a.Ask(ctx, q.Q)
		if o.Err != nil {
			o.Detail = "error: " + o.Err.Error()
		} else {
			o.Correct, o.Detail = Score(q, o.Resp)
			total += o.Resp.LatencyMS
			timed++
		}
		if q.Expect == "answer" {
			rep.Answerable++
			if o.Correct {
				rep.AnswerableCorrect++
			}
		} else {
			rep.Refuse++
			if o.Correct {
				rep.RefuseCorrect++
			}
		}
		cc, ct := CitationAccuracy(q, o.Resp)
		rep.CitCorrect += cc
		rep.CitTotal += ct
		rep.Outcomes = append(rep.Outcomes, o)
		if progress != nil {
			progress(i, o)
		}
	}
	if timed > 0 {
		rep.AvgLatencyMS = float64(total) / float64(timed)
	}
	return rep
}

// Table renders the per-question results and the summary as plain text.
func (r Report) Table() string {
	var b strings.Builder
	tw := tabwriter.NewWriter(&b, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "#\tOK\tEXPECT\tWANT\tSCORE\tMS\tQUESTION\tRESULT")
	for i, o := range r.Outcomes {
		fmt.Fprintf(tw, "%d\t%s\t%s\t%s\t%.2f\t%d\t%s\t%s\n", i+1, mark(o.Correct), o.Expect, want(o.Question),
			o.Resp.TopScore, o.Resp.LatencyMS, trunc(o.Q, 48), o.Detail)
	}
	tw.Flush()
	b.WriteString("\n")
	b.WriteString(r.Summary())
	return b.String()
}

// Summary is the three headline numbers.
func (r Report) Summary() string {
	return fmt.Sprintf("Answerable correct: %d/%d (cited doc+page within ±%d)\nRefusals correct:   %d/%d\nCitation accuracy:  %s\nAverage latency:    %.0f ms (warm model)\n",
		r.AnswerableCorrect, r.Answerable, PageTolerance, r.RefuseCorrect, r.Refuse, r.CitationAccuracyText(), r.AvgLatencyMS)
}

// Markdown renders the report for eval/results.md.
func (r Report) Markdown(meta string) string {
	var b strings.Builder
	b.WriteString("# Nunatak eval results\n\n")
	fmt.Fprintf(&b, "Run: %s  \n%s\n\n", r.When.Format("2006-01-02 15:04 MST"), meta)
	b.WriteString("| Metric | Result |\n|---|---|\n")
	fmt.Fprintf(&b, "| Answerable correct (doc + page ±%d) | %d/%d |\n", PageTolerance, r.AnswerableCorrect, r.Answerable)
	fmt.Fprintf(&b, "| Refusals correct | %d/%d |\n", r.RefuseCorrect, r.Refuse)
	fmt.Fprintf(&b, "| Citation accuracy | %s |\n", r.CitationAccuracyText())
	fmt.Fprintf(&b, "| Average latency (warm model) | %.0f ms |\n\n", r.AvgLatencyMS)
	b.WriteString("| # | OK | Expect | Want | Top score | ms | Question | Result |\n|---|---|---|---|---|---|---|---|\n")
	for i, o := range r.Outcomes {
		fmt.Fprintf(&b, "| %d | %s | %s | %s | %.2f | %d | %s | %s |\n", i+1, mark(o.Correct), o.Expect, want(o.Question),
			o.Resp.TopScore, o.Resp.LatencyMS, mdEscape(o.Q), mdEscape(o.Detail))
	}
	return b.String()
}

func want(q Question) string {
	if q.Expect == "answer" {
		return fmt.Sprintf("%s p.%d", q.Doc, q.Page)
	}
	return "—"
}

func mark(ok bool) string {
	if ok {
		return "✓"
	}
	return "✗"
}

func trunc(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

func mdEscape(s string) string { return strings.ReplaceAll(s, "|", `\|`) }

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

// CitationAccuracy is the share of citations, in answers to answerable
// questions, that point at an expected page (±1).
func (r Report) CitationAccuracy() float64 {
	if r.CitTotal == 0 {
		return 0
	}
	return float64(r.CitCorrect) / float64(r.CitTotal)
}

// CitationAccuracyText formats CitationAccuracy with its counts.
func (r Report) CitationAccuracyText() string {
	if r.CitTotal == 0 {
		return "n/a"
	}
	return fmt.Sprintf("%.0f%% (%d/%d)", 100*r.CitationAccuracy(), r.CitCorrect, r.CitTotal)
}

// Setup is one configuration in an ablation.
type Setup struct {
	Name  string
	Asker Asker
}

// AblationRow is one setup's results.
type AblationRow struct {
	Name   string
	Report Report
}

// AblationMarkdown renders the ablation table.
func AblationMarkdown(rows []AblationRow) string {
	var b strings.Builder
	if len(rows) == 0 {
		return ""
	}
	a, r := rows[0].Report.Answerable, rows[0].Report.Refuse
	fmt.Fprintf(&b, "| Setup | Correct answers (/%d) | Correct refusals (/%d) | Citation accuracy | Avg latency |\n|---|---|---|---|---|\n", a, r)
	for _, row := range rows {
		rep := row.Report
		fmt.Fprintf(&b, "| %s | %d | %d | %s | %.0f ms |\n", row.Name, rep.AnswerableCorrect, rep.RefuseCorrect, rep.CitationAccuracyText(), rep.AvgLatencyMS)
	}
	return b.String()
}

// SummaryJSON is a report's headline numbers.
type SummaryJSON struct {
	Answerable        int     `json:"answerable"`
	AnswerableCorrect int     `json:"answerable_correct"`
	Refuse            int     `json:"refuse"`
	RefuseCorrect     int     `json:"refuse_correct"`
	CitationCorrect   int     `json:"citation_correct"`
	CitationTotal     int     `json:"citation_total"`
	CitationAccuracy  float64 `json:"citation_accuracy"`
	AvgLatencyMS      float64 `json:"avg_latency_ms"`
}

// QuestionJSON is one question's outcome.
type QuestionJSON struct {
	Q       string   `json:"q"`
	Expect  string   `json:"expect"`
	Want    string   `json:"want"`
	Correct bool     `json:"correct"`
	Refused bool     `json:"refused"`
	Reason  string   `json:"reason,omitempty"`
	Score   float64  `json:"score"`
	MS      int64    `json:"ms"`
	Cited   []string `json:"cited"`
	Detail  string   `json:"detail"`
}

// AblationJSON is one ablation row.
type AblationJSON struct {
	Name string `json:"name"`
	SummaryJSON
}

// ResultsJSON is eval/results.json, read by the Insights view.
type ResultsJSON struct {
	When      time.Time      `json:"when"`
	Meta      string         `json:"meta"`
	ColdLoad  map[string]any `json:"cold_load,omitempty"`
	Summary   SummaryJSON    `json:"summary"`
	Ablation  []AblationJSON `json:"ablation,omitempty"`
	Questions []QuestionJSON `json:"questions"`
}

// SummaryJSON returns the headline numbers.
func (r Report) SummaryJSON() SummaryJSON {
	return SummaryJSON{Answerable: r.Answerable, AnswerableCorrect: r.AnswerableCorrect, Refuse: r.Refuse,
		RefuseCorrect: r.RefuseCorrect, CitationCorrect: r.CitCorrect, CitationTotal: r.CitTotal,
		CitationAccuracy: r.CitationAccuracy(), AvgLatencyMS: r.AvgLatencyMS}
}

// JSON builds the results file for the full-system report r.
func (r Report) JSON(meta string, cold map[string]any, ablation []AblationRow) ResultsJSON {
	out := ResultsJSON{When: r.When, Meta: meta, ColdLoad: cold, Summary: r.SummaryJSON(), Questions: []QuestionJSON{}}
	for _, a := range ablation {
		out.Ablation = append(out.Ablation, AblationJSON{Name: a.Name, SummaryJSON: a.Report.SummaryJSON()})
	}
	for _, o := range r.Outcomes {
		q := QuestionJSON{Q: o.Q, Expect: o.Expect, Want: want(o.Question), Correct: o.Correct, Refused: o.Resp.Refused,
			Reason: o.Resp.RefusalReason, Score: o.Resp.TopScore, MS: o.Resp.LatencyMS, Cited: []string{}, Detail: o.Detail}
		for _, c := range o.Resp.Citations {
			q.Cited = append(q.Cited, fmt.Sprintf("%s p.%d", c.Doc, c.Page))
		}
		out.Questions = append(out.Questions, q)
	}
	return out
}
