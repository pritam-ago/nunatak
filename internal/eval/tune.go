package eval

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"text/tabwriter"

	"github.com/pritam-ago/nunatak/internal/answer"
	"github.com/pritam-ago/nunatak/internal/index"
)

// Probe is one question's retrieval outcome, measured once and then judged
// under many gate settings without calling the LLM.
type Probe struct {
	Question
	Signals index.Signals
	// Hit is true if every expected doc+page (±1) is among the retrieved
	// passages, i.e. the answer is reachable if the gate lets it through.
	Hit bool
}

// RetrievedHit reports whether results contain every expected reference.
func RetrievedHit(q Question, results []index.Result) bool {
	for _, ref := range q.Refs() {
		found := false
		for _, r := range results {
			if strings.EqualFold(r.Chunk.Doc, ref.Doc) && abs(r.Chunk.Page-ref.Page) <= PageTolerance {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

// SweepRow is how one gate setting does on the probes.
type SweepRow struct {
	Gate       answer.Gate
	AnswersOK  int // answerable, passed the gate, expected page retrieved
	Answerable int
	RefusalsOK int // refusal questions the gate refused
	Refuse     int
	// Margin is the smallest distance between a correctly handled
	// question's cosine and the threshold that decided it: how far the
	// nearest question is from flipping. Bigger is more robust.
	Margin float64
}

// Total is the number of correctly handled questions.
func (r SweepRow) Total() int { return r.AnswersOK + r.RefusalsOK }

// Judge evaluates one gate on the probes.
func Judge(g answer.Gate, probes []Probe) SweepRow {
	row := SweepRow{Gate: g, Margin: math.Inf(1)}
	for _, p := range probes {
		d := g.Decide(p.Signals)
		ok := false
		if p.Expect == "answer" {
			row.Answerable++
			ok = d.Pass && p.Hit
			if ok {
				row.AnswersOK++
			}
		} else {
			row.Refuse++
			ok = !d.Pass
			if ok {
				row.RefusalsOK++
			}
		}
		if ok {
			row.Margin = math.Min(row.Margin, cosineMargin(g, p.Signals.TopCosine))
		}
	}
	if math.IsInf(row.Margin, 1) {
		row.Margin = 0
	}
	return row
}

// cosineMargin is the distance from c to the nearest cosine threshold.
func cosineMargin(g answer.Gate, c float64) float64 {
	return math.Min(math.Abs(c-g.Pass), math.Abs(c-g.Floor))
}

// CosineSweep tries a single cosine threshold (floor = pass = t), which is
// the MVP's gate, from lo to hi.
func CosineSweep(probes []Probe, lo, hi, step float64) []SweepRow {
	var rows []SweepRow
	for t := lo; t <= hi+1e-9; t += step {
		t = math.Round(t*100) / 100
		rows = append(rows, Judge(answer.Gate{Floor: t, Pass: t}, probes))
	}
	return rows
}

// GridSweep tries combined gates and returns them best first: most
// questions correct, then the widest margin.
func GridSweep(probes []Probe) []SweepRow {
	var rows []SweepRow
	for floor := 0.50; floor <= 0.70+1e-9; floor += 0.02 {
		for pass := floor; pass <= 0.80+1e-9; pass += 0.02 {
			for _, bm := range []float64{0, 0.5, 1, 1.5, 2, 2.5, 3} {
				g := answer.Gate{Floor: round2(floor), Pass: round2(pass), MinBM25: bm}
				rows = append(rows, Judge(g, probes))
			}
		}
	}
	sort.SliceStable(rows, func(a, b int) bool {
		if rows[a].Total() != rows[b].Total() {
			return rows[a].Total() > rows[b].Total()
		}
		return rows[a].Margin > rows[b].Margin
	})
	return rows
}

func round2(x float64) float64 { return math.Round(x*100) / 100 }

// SweepTable renders rows as text.
func SweepTable(rows []SweepRow, withBM25 bool) string {
	var b strings.Builder
	tw := tabwriter.NewWriter(&b, 0, 0, 2, ' ', 0)
	if withBM25 {
		fmt.Fprintln(tw, "FLOOR\tPASS\tBM25/TERM\tANSWERS\tREFUSALS\tTOTAL\tMARGIN")
	} else {
		fmt.Fprintln(tw, "THRESHOLD\tANSWERS\tREFUSALS\tTOTAL\tMARGIN")
	}
	for _, r := range rows {
		if withBM25 {
			fmt.Fprintf(tw, "%.2f\t%.2f\t%.1f\t%d/%d\t%d/%d\t%d\t%.3f\n", r.Gate.Floor, r.Gate.Pass, r.Gate.MinBM25,
				r.AnswersOK, r.Answerable, r.RefusalsOK, r.Refuse, r.Total(), r.Margin)
		} else {
			fmt.Fprintf(tw, "%.2f\t%d/%d\t%d/%d\t%d\t%.3f\n", r.Gate.Pass,
				r.AnswersOK, r.Answerable, r.RefusalsOK, r.Refuse, r.Total(), r.Margin)
		}
	}
	tw.Flush()
	return b.String()
}
