// THROWAWAY SPIKE (TICK-705).
package main

import (
	"syscall"
	"unsafe"
)

type pmc struct {
	cb                                                       uint32
	pageFaults                                               uint32
	peakWS, ws, qPeakPaged, qPaged, qPeakNP, qNP, pf, peakPF uintptr
}

// peakRSS returns PeakWorkingSetSize in bytes.
func peakRSS() uint64 {
	var c pmc
	c.cb = uint32(unsafe.Sizeof(c))
	h, _ := syscall.GetCurrentProcess()
	p := syscall.NewLazyDLL("psapi.dll").NewProc("GetProcessMemoryInfo")
	_, _, _ = p.Call(uintptr(h), uintptr(unsafe.Pointer(&c)), uintptr(c.cb))
	return uint64(c.peakWS)
}
