package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"

	"github.com/pritam-ago/nunatak/internal/eval"
)

func runEval(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("eval", flag.ExitOnError)
	c := commonFlags(fs)
	file := fs.String("file", filepath.Join("eval", "questions.json"), "questions file")
	out := fs.String("out", filepath.Join("eval", "results.md"), "markdown report to write (empty to skip)")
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
	log.Printf("eval: %d questions", len(qs))
	rep := eval.Run(ctx, eng, qs, func(i int, o eval.Outcome) {
		status := "ok"
		if !o.Correct {
			status = "MISS"
		}
		log.Printf("eval %d/%d %s: %s → %s", i+1, len(qs), status, o.Q, o.Detail)
	})
	fmt.Println()
	fmt.Print(rep.Table())
	if *out != "" {
		meta := fmt.Sprintf("Chat model: `%s` · Embedding model: `%s` · gate floor %.2f / pass %.2f / bm25 %.2f · expansion: %v · top-k: %d",
			c.ChatModel, c.EmbedModel, c.Gate.Floor, c.Gate.Pass, c.Gate.MinBM25, c.Expand, c.TopK)
		if err := os.WriteFile(*out, []byte(rep.Markdown(meta)), 0o644); err != nil {
			return err
		}
		fmt.Println("Wrote", *out)
	}
	return nil
}
