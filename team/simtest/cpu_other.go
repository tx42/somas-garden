//go:build !windows

package main

import "time"

// CPU accounting is implemented for Windows only; elsewhere the runner falls
// back to wall time.

var cyclesPerSecond float64

func cpuCounter(int) func() uint64          { return nil }
func calibrateCycles() float64              { return 0 }
func cyclesToDuration(uint64) time.Duration { return 0 }
