package sysmem

import (
	"bufio"
	"os"
	"strconv"
	"strings"
)

// Available returns MemAvailable and MemTotal from /proc/meminfo, in bytes.
func Available() (avail, total uint64, ok bool) {
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		return 0, 0, false
	}
	defer f.Close()
	s := bufio.NewScanner(f)
	for s.Scan() {
		fields := strings.Fields(s.Text())
		if len(fields) < 2 {
			continue
		}
		kb, err := strconv.ParseUint(fields[1], 10, 64)
		if err != nil {
			continue
		}
		switch fields[0] {
		case "MemAvailable:":
			avail = kb * 1024
		case "MemTotal:":
			total = kb * 1024
		}
	}
	return avail, total, avail > 0 && total > 0
}
