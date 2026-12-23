//go:build !unix

package main

import "os"

func peakMemoryMB(*os.ProcessState) int { return 0 } // not measured here
