//go:build unix

package main

import (
	"os"
	"runtime"
	"syscall"
)

// peakMemoryMB is the largest resident size of a finished process or of any
// single command it ran and waited for.
func peakMemoryMB(p *os.ProcessState) int {
	u, ok := p.SysUsage().(*syscall.Rusage)
	if !ok {
		return 0
	}
	if runtime.GOOS == "darwin" || runtime.GOOS == "ios" {
		return int(u.Maxrss >> 20) // bytes here, KiB elsewhere
	}
	return int(u.Maxrss >> 10)
}
