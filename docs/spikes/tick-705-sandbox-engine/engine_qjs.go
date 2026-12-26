// THROWAWAY SPIKE (TICK-705).
package main

import (
	"os"
	"reflect"
	"sync"
	"sync/atomic"
	"time"

	"github.com/fastschema/qjs"
	"github.com/tetratelabs/wazero/sys"
)

// qjsBuild is "upstream" unless the binary was built against the patched fork
// (qjs-fork-nanosleep.patch), which adds Option.Nanosleep. The field is set by
// reflection so that one source tree builds against both, with no build tag.
var qjsBuild = func() string {
	if _, ok := reflect.TypeOf(qjs.Option{}).FieldByName("Nanosleep"); ok {
		return "fork-boundsleep"
	}
	return "upstream"
}()

// capWriter keeps at most 4 KiB of guest output and counts every byte. The
// default qjs Stdout/Stderr is the host's os.Stdout/os.Stderr.
type capWriter struct {
	mu  sync.Mutex
	n   int64
	buf []byte
}

func (w *capWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.n += int64(len(p))
	if room := 4096 - len(w.buf); room > 0 {
		if len(p) < room {
			room = len(p)
		}
		w.buf = append(w.buf, p[:room]...)
	}
	return len(p), nil
}

type qjsInst struct {
	rt       *qjs.Runtime
	out      *capWriter
	deadline atomic.Int64 // unix nanos of the current Eval's deadline
	limit    time.Duration
}

func newQJS(o Opts) (*qjsInst, error) {
	q := &qjsInst{out: &capWriter{}, limit: o.Deadline}
	opt := qjs.Option{
		MemoryLimit:       o.MemLimit,
		MaxExecutionTime:  int(o.Deadline.Milliseconds()),
		DisableFilesystem: true,  // default: read, write and delete in the CWD
		Stdout:            q.out, // default: the host's os.Stdout
		Stderr:            q.out, // default: the host's os.Stderr
		// On-disk wazero compile cache, shared by every engine process in the
		// container, so a replacement child does not recompile qjs.wasm.
		CacheDir: os.Getenv("QJS_CACHE_DIR"),
	}
	if f := reflect.ValueOf(&opt).Elem().FieldByName("Nanosleep"); f.IsValid() {
		// Every guest sleep (os.sleep, the timer and await wait) ends at the deadline.
		f.Set(reflect.ValueOf(sys.Nanosleep(func(ns int64) {
			left := time.Until(time.Unix(0, q.deadline.Load()))
			if left < 0 {
				left = 0
			}
			if time.Duration(ns) >= left {
				// Sleeping would reach the deadline: sleep to it, then abort the
				// call. Returning early instead lets a loop of sleeps run on until
				// QuickJS's next interrupt check (measured: up to 760 ms over).
				time.Sleep(left)
				panic("TICK-705: script deadline reached while sleeping")
			}
			time.Sleep(time.Duration(ns))
		})))
	}
	rt, err := qjs.New(opt)
	if err != nil {
		return nil, err
	}
	rt.Context().SetFunc("host", func(this *qjs.This) (*qjs.Value, error) {
		return this.Context().NewString(o.Host(this.Args()[0].String())), nil
	})
	q.rt = rt
	return q, nil
}

func init() {
	engines["qjs"] = func(o Opts) (Inst, error) { return newQJS(o) }
}

func (q *qjsInst) Eval(src string) (out string, err error) {
	q.deadline.Store(time.Now().Add(q.limit).UnixNano())
	defer func() {
		if r := recover(); r != nil {
			err = recoveredErr(r)
		}
	}()
	v, err := q.rt.Eval("t.js", qjs.Code(src))
	if err != nil {
		return "", err
	}
	defer v.Free()
	return v.String(), nil
}

func (q *qjsInst) Close() {
	defer func() { _ = recover() }()
	q.rt.Close()
}

func (q *qjsInst) EngineMem() uint64 {
	defer func() { _ = recover() }()
	return uint64(q.rt.Mem().Size())
}

func (q *qjsInst) GuestOutput() (int64, string) {
	q.out.mu.Lock()
	defer q.out.mu.Unlock()
	return q.out.n, string(q.out.buf)
}
