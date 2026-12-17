package main

import (
	"flag"
	"fmt"
	"log"
	"path/filepath"
	"strings"
	"time"

	"github.com/pritam-ago/nunatak/internal/index"
	"github.com/pritam-ago/nunatak/internal/index/hnsw"
)

// defaultVectorIndex is the vector index used when --vector-index is not set.
const defaultVectorIndex = "hnsw"

var hnswCfg = hnsw.DefaultConfig()

func hnswFlags(fs *flag.FlagSet) {
	fs.IntVar(&hnswCfg.M, "hnsw-m", hnswCfg.M, "HNSW: links per node (2M on layer 0)")
	fs.IntVar(&hnswCfg.EfConstruction, "hnsw-ef-construction", hnswCfg.EfConstruction, "HNSW: candidate list size at build time")
	fs.IntVar(&hnswCfg.EfSearch, "hnsw-ef-search", hnswCfg.EfSearch, "HNSW: candidate list size at query time")
}

// hnswPath is the graph file next to the index: data/index.hnsw.
func hnswPath(indexPath string) string {
	return strings.TrimSuffix(indexPath, filepath.Ext(indexPath)) + ".hnsw"
}

// useVectorIndex attaches the chosen vector searcher to a loaded index,
// loading a saved HNSW graph or rebuilding it if missing or stale.
func useVectorIndex(idx *index.Index, kind, indexPath string) error {
	switch kind {
	case "brute":
		idx.UseVectorSearcher(index.NewBruteForce(idx))
		return nil
	case "hnsw":
		h, ok, err := index.LoadHNSW(hnswPath(indexPath), idx, hnswCfg)
		if err != nil {
			return err
		}
		if !ok {
			return buildVectorIndex(idx, kind, indexPath)
		}
		idx.UseVectorSearcher(h)
		return nil
	default:
		return fmt.Errorf("unknown --vector-index %q (want hnsw or brute)", kind)
	}
}

// buildVectorIndex builds the chosen vector index and saves it.
func buildVectorIndex(idx *index.Index, kind, indexPath string) error {
	if kind != "hnsw" {
		return useVectorIndex(idx, kind, indexPath)
	}
	start := time.Now()
	h := index.BuildHNSW(idx, hnswCfg)
	idx.UseVectorSearcher(h)
	if err := index.SaveHNSW(hnswPath(indexPath), idx, h); err != nil {
		return fmt.Errorf("save HNSW graph: %w", err)
	}
	log.Printf("hnsw: built graph over %d chunks (M=%d, efConstruction=%d) in %s → %s",
		h.G.Len(), hnswCfg.M, hnswCfg.EfConstruction, time.Since(start).Round(time.Millisecond), hnswPath(indexPath))
	return nil
}

// saveVectorIndex persists the current vector searcher after an update.
func saveVectorIndex(idx *index.Index, indexPath string) error {
	if h, ok := idx.VectorSearcher().(*index.HNSW); ok {
		return index.SaveHNSW(hnswPath(indexPath), idx, h)
	}
	return nil
}
