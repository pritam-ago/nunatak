//go:build !windows && !linux

package sysmem

// Available is not implemented on this platform.
func Available() (avail, total uint64, ok bool) { return 0, 0, false }
