package main

import (
	"fmt"
	"io"
	"os"
	"reflect"
	"time"

	"github.com/fastschema/qjs"
	"github.com/tetratelabs/wazero/sys"
)

const (
	guestMemory = 64 << 20
	turnLimitMs = 50
)

// newEngine starts one runtime with the settings that TICK-705 requires: no
// file system, and guest output kept away from the process's own stdout.
func newEngine(limitMs int) (*qjs.Runtime, error) {
	opt := qjs.Option{
		MemoryLimit:       guestMemory,
		MaxExecutionTime:  limitMs,
		DisableFilesystem: true,
		Stdout:            io.Discard,
		Stderr:            io.Discard,
		CacheDir:          os.Getenv("QJS_CACHE_DIR"),
	}
	// Only the builds with TICK-705's patch have this field. It is set by
	// reflection so that one source builds with and without the patch.
	if recordSleeps {
		reflect.ValueOf(&opt).Elem().FieldByName("Nanosleep").Set(reflect.ValueOf(sys.Nanosleep(func(ns int64) {
			sleeps = append(sleeps, ns)
			time.Sleep(time.Duration(ns))
		})))
	}
	return qjs.New(opt)
}

var (
	_, recordSleeps = reflect.TypeOf(qjs.Option{}).FieldByName("Nanosleep")
	sleeps          []int64 // every sleep the engine asked for, in nanoseconds
)

func timedEval(rt *qjs.Runtime, src string, flags ...qjs.EvalOptionFunc) (time.Duration, string, error) {
	start := time.Now()
	out, err := eval(rt, src, flags...)
	return time.Since(start), out, err
}

// eval runs one script. qjs panics on some engine failures.
func eval(rt *qjs.Runtime, src string, flags ...qjs.EvalOptionFunc) (out string, err error) {
	defer func() {
		if r := recover(); r != nil {
			out, err = "", fmt.Errorf("panic: %v", r)
		}
	}()
	v, err := rt.Eval("app.js", append([]qjs.EvalOptionFunc{qjs.Code(src)}, flags...)...)
	if err != nil {
		return "", err
	}
	defer v.Free()
	return v.String(), nil
}
