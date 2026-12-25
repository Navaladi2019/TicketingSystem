// THROWAWAY SPIKE (TICK-705).
package main

import "github.com/dlclark/regexp2/v2"

// goja-rx: goja plus the only regex knob available to an embedder, the
// process-wide regexp2.DefaultMatchTimeout (goja's compileRegexp2 sets none).
// Safe here because every case runs in its own child process.
func init() {
	engines["goja-rx"] = func(o Opts) (Inst, error) {
		regexp2.DefaultMatchTimeout = o.Deadline
		return engines["goja"](o)
	}
}
