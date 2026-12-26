// THROWAWAY SPIKE (TICK-705).
package main

import (
	"os"
	"strconv"
	"strings"
)

// peakRSS returns VmHWM (peak resident set) in bytes.
func peakRSS() uint64 {
	b, _ := os.ReadFile("/proc/self/status")
	for _, l := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(l, "VmHWM:") {
			f := strings.Fields(l)
			kb, _ := strconv.ParseUint(f[1], 10, 64)
			return kb << 10
		}
	}
	return 0
}
