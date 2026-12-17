package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/pritam-ago/nunatak/internal/answer"
	"github.com/pritam-ago/nunatak/internal/eval"
	"github.com/pritam-ago/nunatak/internal/index"
	"github.com/pritam-ago/nunatak/internal/ollama"
)

// coldLoad unloads both models, then times the first embedding and chat
// calls, so eval latencies exclude model loading and report it separately.
type coldLoad struct {
	EmbedMS, ChatMS int64
}

func measureColdLoad(ctx context.Context, c *config) (coldLoad, error) {
	_ = ollama.Unload(ctx, c.OllamaURL, c.ChatModel, false)
	_ = ollama.Unload(ctx, c.OllamaURL, c.EmbedModel, true)
	var cl coldLoad
	t := time.Now()
	if _, err := c.embedder().EmbedQuery(ctx, "warm up"); err != nil {
		return cl, err
	}
	cl.EmbedMS = time.Since(t).Milliseconds()
	t = time.Now()
	if _, err := c.chat().Chat(ctx, "Reply with OK.", "OK?"); err != nil {
		return cl, withModelHint(err, c.ChatModel)
	}
	cl.ChatMS = time.Since(t).Milliseconds()
	return cl, nil
}

func (cl coldLoad) String() string {
	return fmt.Sprintf("cold model load (excluded from latency): embeddings %d ms, chat %d ms", cl.EmbedMS, cl.ChatMS)
}

func runEval(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("eval", flag.ExitOnError)
	c := commonFlags(fs)
	file := fs.String("file", filepath.Join("eval", "questions.json"), "questions file")
	out := fs.String("out", filepath.Join("eval", "results.md"), "markdown report to write (empty to skip)")
	ablation := fs.Bool("ablation", false, "run the ablation: vectors only → +BM25 → +gate → +citation check → +expansion")
	if _, err := parse(fs, args); err != nil {
		return err
	}
	qs, err := eval.Load(*file)
	if err != nil {
		return err
	}
	eng, _, err := c.engine(ctx, c.ChatModel, c.EmbedModel)
	if err != nil {
		return err
	}
	log.Printf("eval: measuring cold model load…")
	cl, err := measureColdLoad(ctx, c)
	if err != nil {
		return err
	}
	log.Print(cl)

	meta := fmt.Sprintf("Chat model: `%s` · Embedding model: `%s` · vector index: %s · gate floor %.2f / pass %.2f / bm25 %.1f · expansion: %v (band %.2f) · top-k: %d  \n%s.",
		c.ChatModel, c.EmbedModel, c.VectorIndex, c.Gate.Floor, c.Gate.Pass, c.Gate.MinBM25, c.Expand, c.ExpandBand, c.TopK, cl)

	if !*ablation {
		rep := runOne(ctx, "eval", eng, qs)
		fmt.Println()
		fmt.Print(rep.Table())
		fmt.Println(cl)
		return writeReports(*out, rep.Markdown(meta), rep.JSON(meta, cl.json(), nil))
	}

	setups := ablationSetups(eng, c)
	var rows []eval.AblationRow
	for _, s := range setups {
		log.Printf("ablation: %s", s.Name)
		rows = append(rows, eval.AblationRow{Name: s.Name, Report: runOne(ctx, s.Name, s.Asker, qs)})
	}
	table := eval.AblationMarkdown(rows)
	fmt.Println()
	fmt.Print(table)
	fmt.Println(cl)
	full := rows[len(rows)-1].Report
	md := full.Markdown(meta)
	md = strings.Replace(md, "# Nunatak eval results\n\n", "# Nunatak eval results\n\n## Ablation\n\n"+table+
		"\nEach row adds one component to the row above. \"Citation accuracy\" is the share of citations, in answers to answerable questions, that point at an expected page (±1). Latency excludes the cold model load.\n\n## Full system, per question\n\n", 1)
	return writeReports(*out, md, full.JSON(meta, cl.json(), rows))
}

func runOne(ctx context.Context, name string, a eval.Asker, qs []eval.Question) eval.Report {
	return eval.Run(ctx, a, qs, func(i int, o eval.Outcome) {
		status := "ok"
		if !o.Correct {
			status = "MISS"
		}
		log.Printf("%s %d/%d %s: %s → %s", name, i+1, len(qs), status, o.Q, o.Detail)
	})
}

// ablationSetups builds the cumulative ablation from the full engine.
func ablationSetups(full *answer.Engine, c *config) []eval.Setup {
	h := full.Retriever.(*index.Hybrid)
	vecOnly := *h
	vecOnly.UseBM25 = false

	mk := func(r index.Retriever, gate, cite, expand bool) *answer.Engine {
		e := *full
		e.Retriever = r
		e.NoGate = !gate
		e.NoCitationCheck = !cite
		if !expand {
			e.Expander = nil
		}
		return &e
	}
	setups := []eval.Setup{
		{Name: "Vectors only", Asker: mk(&vecOnly, false, false, false)},
		{Name: "+ BM25 hybrid (RRF)", Asker: mk(h, false, false, false)},
		{Name: "+ evidence gate", Asker: mk(h, true, false, false)},
		{Name: "+ citation check", Asker: mk(h, true, true, false)},
	}
	if c.Expand {
		setups = append(setups, eval.Setup{Name: "+ query expansion (full system)", Asker: mk(h, true, true, true)})
	}
	return setups
}

func writeReport(path, md string) error {
	if path == "" {
		return nil
	}
	if err := os.WriteFile(path, []byte(md), 0o644); err != nil {
		return err
	}
	fmt.Println("Wrote", path)
	return nil
}

// withModelHint adds a smaller-model suggestion when the chat model fails
// to load (usually not enough memory).
func withModelHint(err error, model string) error {
	if err == nil {
		return nil
	}
	return ollama.WithLoadHint(err, model)
}

func (cl coldLoad) json() map[string]any {
	return map[string]any{"embed_ms": cl.EmbedMS, "chat_ms": cl.ChatMS}
}

// writeReports writes results.md and, next to it, results.json for the
// Insights view.
func writeReports(mdPath, md string, js eval.ResultsJSON) error {
	if err := writeReport(mdPath, md); err != nil || mdPath == "" {
		return err
	}
	b, err := json.MarshalIndent(js, "", "  ")
	if err != nil {
		return err
	}
	jsPath := strings.TrimSuffix(mdPath, filepath.Ext(mdPath)) + ".json"
	if err := os.WriteFile(jsPath, b, 0o644); err != nil {
		return err
	}
	fmt.Println("Wrote", jsPath)
	return nil
}
