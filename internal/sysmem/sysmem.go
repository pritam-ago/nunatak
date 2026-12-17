// Package sysmem reports available physical memory, to warn before a large
// model is loaded on a machine that is short of RAM.
package sysmem

import "fmt"

// LowThreshold is the available-RAM level below which Nunatak warns.
const LowThreshold = 4 << 30 // 4 GiB

// Warning returns a warning if available RAM is below LowThreshold, or ""
// if memory is fine or cannot be measured on this platform.
func Warning() string {
	avail, total, ok := Available()
	if !ok || avail >= LowThreshold {
		return ""
	}
	return fmt.Sprintf("only %.1f GB of %.1f GB RAM is available; Ollama may fail to load the chat model or be stopped for low memory. "+
		"Close other programs, or use a smaller model (--chat-model qwen3:4b).", gb(avail), gb(total))
}

func gb(b uint64) float64 { return float64(b) / (1 << 30) }
