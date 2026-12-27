package main

import (
	"fmt"
	"io"
	"os"
	"reflect"
	"sync/atomic"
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
	// Only the build with TICK-705's sleep patch has this field. It is set by
	// reflection so that one source builds with and without the patch.
	if f := reflect.ValueOf(&opt).Elem().FieldByName("Nanosleep"); f.IsValid() {
		f.Set(reflect.ValueOf(sys.Nanosleep(sleepUntilLimit)))
	}
	return qjs.New(opt)
}

// turnEnds is the end of the current turn in Unix nanoseconds, for the sleep
// patch only.
var turnEnds atomic.Int64

func sleepUntilLimit(ns int64) {
	left := time.Until(time.Unix(0, turnEnds.Load()))
	if time.Duration(ns) < left {
		time.Sleep(time.Duration(ns))
		return
	}
	time.Sleep(left)
	panic("turn limit reached while sleeping")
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
