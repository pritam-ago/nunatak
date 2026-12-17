package ingest

import (
	"context"
	"fmt"
	"log"

	"github.com/pritam-ago/nunatak/internal/index"
)

// Options control how a PDF becomes chunks.
type Options struct {
	ChunkSize int
	Overlap   int
	Lang      string // "en" drops non-English sentences; "" keeps everything
	BatchSize int    // chunks per embedding request
}

// DefaultOptions are the ingest defaults.
func DefaultOptions() Options {
	return Options{ChunkSize: DefaultChunkSize, Overlap: DefaultChunkOverlap, Lang: "", BatchSize: 32}
}

// Embedder embeds passages for the index.
type Embedder interface {
	EmbedDocuments(ctx context.Context, texts []string) ([][]float32, error)
}

// ChunkFile extracts, filters and chunks one PDF.
func ChunkFile(path string, opt Options) ([]index.Chunk, error) {
	pages, err := ExtractPages(path)
	if err != nil {
		return nil, err
	}
	if opt.Lang != "" {
		pages = FilterLanguage(pages, opt.Lang)
	}
	return ChunkPages(DocName(path), pages, opt.ChunkSize, opt.Overlap), nil
}

// EmbedChunks embeds chunk texts in batches.
func EmbedChunks(ctx context.Context, emb Embedder, chunks []index.Chunk, batch int) ([][]float32, error) {
	if batch <= 0 {
		batch = 32
	}
	vectors := make([][]float32, 0, len(chunks))
	for i := 0; i < len(chunks); i += batch {
		end := min(i+batch, len(chunks))
		texts := make([]string, end-i)
		for j := range texts {
			texts[j] = chunks[i+j].Text
		}
		vs, err := emb.EmbedDocuments(ctx, texts)
		if err != nil {
			return nil, fmt.Errorf("embed chunks %d-%d: %w", i+1, end, err)
		}
		vectors = append(vectors, vs...)
		if len(chunks) > batch {
			log.Printf("ingest: embedded %d/%d chunks", end, len(chunks))
		}
	}
	return vectors, nil
}
