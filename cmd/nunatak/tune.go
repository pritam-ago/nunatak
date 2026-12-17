package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"text/tabwriter"

	"github.com/pritam-ago/nunatak/internal/eval"
	"github.com/pritam-ago/nunatak/internal/index"
)

// runTune measures retrieval signals for every eval question once, then
// replays the gate decision under many thresholds. No LLM calls.
func runTune(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("tune", flag.ExitOnError)
	c := commonFlags(fs)
	file := fs.String("file", filepath.Join("eval", "questions.json"), "questions file")
	top := fs.Int("top", 15, "how many combined-gate settings to print")
	if _, err := parse(fs, args); err != nil {
		return err
	}
	qs, err := eval.Load(*file)
	if err != nil {
		return err
	}
	eng, _, err := c.engine(ctx, c.EmbedModel)
	if err != nil {
		return err
	}

	var probes []eval.Probe
	for _, q := range qs {
		ret, err := eng.Retriever.Retrieve(ctx, index.Query{Text: q.Q, K: c.TopK})
		if err != nil {
			return err
		}
		probes = append(probes, eval.Probe{Question: q, Signals: ret.Signals, Hit: eval.RetrievedHit(q, ret.Results)})
	}

	// Per-question signals, sorted by cosine, so the gap between on-topic
	// and off-topic questions is visible.
	sorted := append([]eval.Probe(nil), probes...)
	sort.Slice(sorted, func(a, b int) bool { return sorted[a].Signals.TopCosine > sorted[b].Signals.TopCosine })
	tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "COSINE\tBM25/TERM\tAGREE\tEXPECT\tRETRIEVED\tQUESTION")
	for _, p := range sorted {
		hit := "-"
		if p.Expect == "answer" {
			hit = map[bool]string{true: "yes", false: "NO"}[p.Hit]
		}
		fmt.Fprintf(tw, "%.3f\t%.2f\t%v\t%s\t%s\t%s\n", p.Signals.TopCosine, p.Signals.BM25Norm, p.Signals.Agree, p.Expect, hit, preview(p.Q, 60))
	}
	tw.Flush()

	fmt.Println("\nCosine-only gate (the MVP gate): refuse below the threshold")
	fmt.Print(eval.SweepTable(eval.CosineSweep(probes, 0.50, 0.80, 0.01), false))

	rows := eval.GridSweep(probes)
	fmt.Printf("\nCombined gate, best %d settings (most correct, then widest cosine margin)\n", *top)
	fmt.Print(eval.SweepTable(rows[:min(*top, len(rows))], true))

	cur := eval.Judge(c.Gate, probes)
	fmt.Printf("\nCurrent gate (floor %.2f, pass %.2f, bm25/term %.1f): answers %d/%d, refusals %d/%d, margin %.3f\n",
		c.Gate.Floor, c.Gate.Pass, c.Gate.MinBM25, cur.AnswersOK, cur.Answerable, cur.RefusalsOK, cur.Refuse, cur.Margin)
	fmt.Println(`"Answers" counts questions that pass the gate AND have the expected page among the retrieved passages.`)
	return nil
}
