// THROWAWAY SPIKE (TICK-705).
package main

import (
	"github.com/fastschema/qjs"
)

type qjsInst struct{ rt *qjs.Runtime }

func init() {
	engines["qjs"] = func(o Opts) (Inst, error) {
		rt, err := qjs.New(qjs.Option{
			MemoryLimit:       o.MemLimit,
			MaxExecutionTime:  int(o.Deadline.Milliseconds()),
			DisableFilesystem: true, // default is read-write access to the CWD
		})
		if err != nil {
			return nil, err
		}
		rt.Context().SetFunc("host", func(this *qjs.This) (*qjs.Value, error) {
			return this.Context().NewString(o.Host(this.Args()[0].String())), nil
		})
		return &qjsInst{rt: rt}, nil
	}
}

func (q *qjsInst) Eval(src string) (string, error) {
	v, err := q.rt.Eval("t.js", qjs.Code(src))
	if err != nil {
		return "", err
	}
	defer v.Free()
	return v.String(), nil
}

func (q *qjsInst) Close() { q.rt.Close() }

func (q *qjsInst) EngineMem() uint64 { return uint64(q.rt.Mem().Size()) }
