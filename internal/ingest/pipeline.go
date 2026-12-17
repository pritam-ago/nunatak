package ingest

import (
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"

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

// Reindex re-ingests the named library files into idx incrementally: each
// document's old chunks are removed and its new chunks added, updating BM25
// and the vector index in place. A file that no longer exists is removed
// from the index. Non-PDF names are ignored. It returns the documents changed.
func Reindex(ctx context.Context, idx *index.Index, dir string, files []string, opt Options, emb Embedder) ([]string, error) {
	var done []string
	for _, name := range files {
		if !strings.EqualFold(filepath.Ext(name), ".pdf") {
			continue
		}
		path := filepath.Join(dir, name)
		doc := DocName(path)
		if _, err := os.Stat(path); os.IsNotExist(err) {
			if err := idx.ReplaceDoc(doc, nil, nil); err != nil {
				return done, err
			}
			log.Printf("reindex: %s removed", doc)
			done = append(done, doc)
			continue
		}
		chunks, err := ChunkFile(path, opt)
		if err != nil {
			return done, fmt.Errorf("reindex %s: %w", doc, err)
		}
		vecs, err := EmbedChunks(ctx, emb, chunks, opt.BatchSize)
		if err != nil {
			return done, fmt.Errorf("reindex %s: %w", doc, err)
		}
		if err := idx.ReplaceDoc(doc, chunks, vecs); err != nil {
			return done, err
		}
		log.Printf("reindex: %s now has %d chunks", doc, len(chunks))
		done = append(done, doc)
	}
	return done, nil
}
