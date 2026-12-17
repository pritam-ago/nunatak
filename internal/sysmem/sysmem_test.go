package sysmem

import (
	"runtime"
	"testing"
)

func TestAvailable(t *testing.T) {
	avail, total, ok := Available()
	if runtime.GOOS != "windows" && runtime.GOOS != "linux" {
		if ok {
			t.Fatal("unexpected measurement on unsupported OS")
		}
		return
	}
	if !ok || total == 0 || avail == 0 || avail > total {
		t.Fatalf("avail %d total %d ok %v", avail, total, ok)
	}
}
