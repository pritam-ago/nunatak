package main

import (
	"fmt"

	"github.com/pritam-ago/nunatak/internal/index"
)

// defaultVectorIndex is the vector index used when --vector-index is not set.
const defaultVectorIndex = "brute"

// useVectorIndex attaches the chosen vector searcher to a loaded index.
func useVectorIndex(idx *index.Index, kind, indexPath string) error {
	switch kind {
	case "brute":
		idx.UseVectorSearcher(index.NewBruteForce(idx))
		return nil
	default:
		return fmt.Errorf("unknown --vector-index %q (want brute)", kind)
	}
}

// buildVectorIndex builds and saves the chosen vector index after ingest.
func buildVectorIndex(idx *index.Index, kind, indexPath string) error {
	return useVectorIndex(idx, kind, indexPath)
}
