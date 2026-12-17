package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/pritam-ago/nunatak/internal/answer"
	"github.com/pritam-ago/nunatak/internal/index"
	"github.com/pritam-ago/nunatak/internal/library"
)

func loadSafety(libDir string) (*answer.SafetyConfig, error) {
	m, err := library.LoadManifest(libDir)
	if err != nil {
		return nil, err
	}
	cfg := &answer.SafetyConfig{Docs: map[string]bool{}}
	for _, d := range m.Tagged("safety") {
		cfg.Docs[d] = true
	}
	return cfg, nil
}

func runAsk(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("ask", flag.ExitOnError)
	c := commonFlags(fs)
	asJSON := fs.Bool("json", false, "print the full JSON response")
	retrieveOnly := fs.Bool("retrieve-only", false, "print the gate decision and ranked passages without an answer (for tuning)")
	safetyOnly := fs.Bool("safety", false, "with --retrieve-only: search only documents tagged safety")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	q := strings.TrimSpace(strings.Join(pos, " "))
	if q == "" {
		return errors.New(`usage: nunatak ask "your question"`)
	}

	if *retrieveOnly {
		eng, _, err := c.engine(ctx, c.EmbedModel)
		if err != nil {
			return err
		}
		var ret index.Retrieval
		var dec answer.GateDecision
		var rewrites []string
		if *safetyOnly {
			docs := eng.Safety.Docs
			ret, err = eng.Retriever.Retrieve(ctx, index.Query{Text: q, K: c.TopK, Filter: func(ch index.Chunk) bool { return docs[ch.Doc] }})
			dec = eng.Gate.Decide(ret.Signals)
		} else {
			ret, dec, rewrites, err = eng.Retrieve(ctx, q)
		}
		if err != nil {
			return err
		}
		fmt.Printf("gate %s: %s\n", map[bool]string{true: "PASS", false: "REFUSE"}[dec.Pass], dec.Rule)
		fmt.Printf("signals: cosine %.4f · bm25/term %.2f · agree %v\n", dec.Signals.TopCosine, dec.Signals.BM25Norm, dec.Signals.Agree)
		if len(rewrites) > 0 {
			fmt.Printf("rewrites: %q\n", rewrites)
		}
		for i, r := range ret.Results {
			fmt.Printf("[S%d] %s p.%d  cos=%.3f vec#%d bm25=%.2f bm25#%d rrf=%.4f\n     %s\n", i+1, r.Chunk.Doc, r.Chunk.Page,
				r.Cosine, r.VecRank, r.BM25, r.BM25Rank, r.RRF, preview(r.Chunk.Text, 160))
		}
		return nil
	}

	eng, _, err := c.engine(ctx, c.ChatModel, c.EmbedModel)
	if err != nil {
		return err
	}
	resp, err := eng.Ask(ctx, q)
	if err != nil {
		return err
	}
	if *asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(resp)
	}
	if resp.Safety {
		if p := resp.SafetyPassage; p != nil {
			fmt.Printf("!! EMERGENCY STEPS FROM THE MANUAL (%s, p.%d):\n%s\n\n", p.Doc, p.Page, p.Text)
		} else {
			fmt.Printf("!! %s\n\n", resp.SafetyNote)
		}
	}
	if len(resp.Rewrites) > 0 {
		fmt.Printf("(rewrote your question as: %s)\n", strings.Join(resp.Rewrites, " | "))
	}
	fmt.Println(resp.Answer)
	for _, ci := range resp.Citations {
		fmt.Printf("  [%s] %s, p.%d\n", ci.Tag, ci.Doc, ci.Page)
	}
	reason := ""
	if resp.Refused {
		reason = ", refused: " + resp.RefusalReason
	}
	fmt.Printf("(%d ms, gate: %s%s)\n", resp.LatencyMS, resp.Gate.Rule, reason)
	return nil
}

func preview(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}
