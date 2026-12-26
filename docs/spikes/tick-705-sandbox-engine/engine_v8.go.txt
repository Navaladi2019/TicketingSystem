//go:build v8

// THROWAWAY SPIKE (TICK-705). Baseline only: needs CGo.
package main

import (
	"time"

	v8 "github.com/tommie/v8go"
)

type v8Inst struct {
	iso *v8.Isolate
	ctx *v8.Context
	o   Opts
}

func init() {
	engines["v8"] = func(o Opts) (Inst, error) {
		var opts []v8.IsolateOption
		if o.MemLimit > 0 {
			opts = append(opts, v8.WithResourceConstraints(0, uint64(o.MemLimit)))
		}
		iso := v8.NewIsolate(opts...)
		g := v8.NewObjectTemplate(iso)
		fn := v8.NewFunctionTemplate(iso, func(info *v8.FunctionCallbackInfo) *v8.Value {
			v, _ := v8.NewValue(iso, o.Host(info.Args()[0].String()))
			return v
		})
		_ = g.Set("host", fn)
		return &v8Inst{iso: iso, ctx: v8.NewContext(iso, g), o: o}, nil
	}
}

func (e *v8Inst) Eval(src string) (string, error) {
	if e.o.Deadline > 0 {
		t := time.AfterFunc(e.o.Deadline, e.iso.TerminateExecution)
		defer t.Stop()
	}
	v, err := e.ctx.RunScript(src, "t.js")
	if err != nil {
		return "", err
	}
	return v.String(), nil
}

func (e *v8Inst) Close() { e.ctx.Close(); e.iso.Dispose() }
