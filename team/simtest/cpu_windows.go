//go:build windows

package main

import (
	"syscall"
	"time"
	"unsafe"
)

// Process CPU time from QueryProcessCycleTime: cycle counts of every thread of
// the process, far finer than GetProcessTimes' 15.6 ms clock tick. Cycles are
// converted to time with a rate calibrated once at start-up.

var (
	kernel32              = syscall.NewLazyDLL("kernel32.dll")
	queryProcessCycleTime = kernel32.NewProc("QueryProcessCycleTime")
	cyclesPerSecond       float64
)

const processQueryLimitedInformation = 0x1000

func openProcess(pid int) (syscall.Handle, error) {
	return syscall.OpenProcess(processQueryLimitedInformation, false, uint32(pid))
}

func processCycles(h syscall.Handle) uint64 {
	var c uint64
	r, _, _ := queryProcessCycleTime.Call(uintptr(h), uintptr(unsafe.Pointer(&c)))
	if r == 0 {
		return 0
	}
	return c
}

// calibrateCycles spins this process on one thread for a short while and
// divides its cycle count by the wall time taken.
func calibrateCycles() float64 {
	self, err := syscall.GetCurrentProcess()
	if err != nil {
		return 0
	}
	c0, t0 := processCycles(self), time.Now()
	x := 0
	for time.Since(t0) < 300*time.Millisecond {
		x++
	}
	_ = x
	return float64(processCycles(self)-c0) / time.Since(t0).Seconds()
}

func cyclesToDuration(c uint64) time.Duration {
	if cyclesPerSecond <= 0 {
		return 0
	}
	return time.Duration(float64(c) / cyclesPerSecond * float64(time.Second))
}

// cpuCounter returns a reader of a process's cycle count, or nil if the process
// cannot be opened.
func cpuCounter(pid int) func() uint64 {
	h, err := openProcess(pid)
	if err != nil {
		return nil
	}
	return func() uint64 { return processCycles(h) }
}
