package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"path/filepath"
	"time"

	"github.com/pritam-ago/nunatak/internal/index"
	"github.com/pritam-ago/nunatak/internal/ingest"
	"github.com/pritam-ago/nunatak/internal/ollama"
)

func ingestFlags(fs *flag.FlagSet) *ingest.Options {
	o := ingest.DefaultOptions()
	fs.IntVar(&o.ChunkSize, "chunk-size", o.ChunkSize, "chunk size in characters")
	fs.IntVar(&o.Overlap, "overlap", o.Overlap, "chunk overlap in characters")
	fs.IntVar(&o.BatchSize, "batch", o.BatchSize, "chunks per embedding request")
	fs.StringVar(&o.Lang, "lang", o.Lang, `keep only sentences in this language ("en"), or "" for all`)
	return &o
}

func runIngest(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("ingest", flag.ExitOnError)
	c := commonFlags(fs)
	opt := ingestFlags(fs)
	if _, err := parse(fs, args); err != nil {
		return err
	}

	files, err := ingest.ListPDFs(c.Library)
	if err != nil {
		return err
	}
	if len(files) == 0 {
		return fmt.Errorf("no PDFs in %s: add some, or run scripts/fetch-library.ps1 (Windows) or scripts/fetch-library.sh", c.Library)
	}
	if err := ollama.RequireModels(ctx, c.OllamaURL, c.EmbedModel); err != nil {
		return err
	}

	start := time.Now()
	var chunks []index.Chunk
	for _, f := range files {
		cs, err := ingest.ChunkFile(f, *opt)
		if err != nil {
			log.Printf("ingest: skipping %s: %v", filepath.Base(f), err)
			continue
		}
		log.Printf("ingest: %s: %d chunks", ingest.DocName(f), len(cs))
		chunks = append(chunks, cs...)
	}
	if len(chunks) == 0 {
		return errors.New("no text extracted from any PDF (are they scanned images?)")
	}
	vectors, err := ingest.EmbedChunks(ctx, c.embedder(), chunks, opt.BatchSize)
	if err != nil {
		return err
	}
	idx, err := index.New(c.EmbedModel, chunks, vectors)
	if err != nil {
		return err
	}
	idx.Lang = opt.Lang
	if err := idx.Save(c.IndexPath); err != nil {
		return fmt.Errorf("save index: %w", err)
	}
	if err := buildVectorIndex(idx, c.VectorIndex, c.IndexPath); err != nil {
		return err
	}
	fmt.Printf("Indexed %d chunks from %d documents (%d-dim vectors, %s vector index) in %s → %s\n",
		len(chunks), len(idx.Docs()), idx.Dim, c.VectorIndex, time.Since(start).Round(time.Second), c.IndexPath)
	return nil
}
