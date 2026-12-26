// THROWAWAY SPIKE (TICK-705).
package main

import (
	"runtime/metrics"
	"sync/atomic"
	"time"

	"github.com/dop251/goja"
)

// Goja has no memory limit API. The best available cap is a watchdog that
// samples the Go heap (process-wide, not per runtime) and calls Interrupt.
type gojaInst struct {
	vm   *goja.Runtime
	o    Opts
	base uint64
}

func init() {
	engines["goja"] = func(o Opts) (Inst, error) {
		vm := goja.New()
		_ = vm.Set("host", func(s string) string { return o.Host(s) })
		return &gojaInst{vm: vm, o: o, base: heapBytes()}, nil
	}
}

func heapBytes() uint64 {
	s := []metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}}
	metrics.Read(s)
	return s[0].Value.Uint64()
}

func (g *gojaInst) Eval(src string) (string, error) {
	g.vm.ClearInterrupt()
	stop := make(chan struct{})
	defer close(stop)
	if g.o.Deadline > 0 {
		t := time.AfterFunc(g.o.Deadline, func() { g.vm.Interrupt("deadline") })
		defer t.Stop()
	}
	var fired atomic.Bool
	if g.o.MemLimit > 0 {
		go func() {
			tk := time.NewTicker(time.Millisecond)
			defer tk.Stop()
			for {
				select {
				case <-stop:
					return
				case <-tk.C:
					if h := heapBytes(); h > g.base+uint64(g.o.MemLimit) && !fired.Load() {
						fired.Store(true)
						g.vm.Interrupt("memory cap (watchdog)")
					}
				}
			}
		}()
	}
	v, err := g.vm.RunString(src)
	if err != nil {
		return "", err
	}
	return v.String(), nil
}

func (g *gojaInst) Close() {}
