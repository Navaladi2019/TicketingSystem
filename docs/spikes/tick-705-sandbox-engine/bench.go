// THROWAWAY SPIKE (TICK-705). Timing run: needs a CPU slot (owner rule).
package main

import (
	"encoding/json"
	"fmt"
	"sort"
	"time"
)

// handlerJS maps 50 fields and makes one host call.
const handlerJS = `function handle(inJSON){ const r=JSON.parse(inJSON); const o={};
 for (let i=0;i<50;i++){ const v=r['f'+i]; o['out_'+i]= typeof v==='string' ? v.toUpperCase() : v*2; }
 o.owner = JSON.parse(host(String(r.f1)));
 return JSON.stringify(o); }`

func input(i int) string {
	m := map[string]any{}
	for f := 0; f < 50; f++ {
		if f%2 == 0 {
			m[fmt.Sprintf("f%d", f)] = fmt.Sprintf("value-%d-%d", i, f)
		} else {
			m[fmt.Sprintf("f%d", f)] = i + f
		}
	}
	b, _ := json.Marshal(m)
	q, _ := json.Marshal(string(b))
	return "handle(" + string(q) + ")"
}

func pct(d []time.Duration, p float64) time.Duration {
	sort.Slice(d, func(i, j int) bool { return d[i] < d[j] })
	return d[int(float64(len(d)-1)*p)]
}

func bench(engine string, n int) {
	mk := engines[engine]
	o := Opts{MemLimit: memCap, Deadline: deadline, Host: host}
	// Fresh runtime start: create, load handler, close.
	starts := make([]time.Duration, 0, n/10)
	for i := 0; i < n/10; i++ {
		t0 := time.Now()
		inst, err := mk(o)
		if err != nil {
			panic(err)
		}
		if _, err := inst.Eval(handlerJS); err != nil {
			panic(err)
		}
		starts = append(starts, time.Since(t0))
		inst.Close()
	}
	// Warm handler calls on one runtime.
	inst, _ := mk(o)
	defer inst.Close()
	_, _ = inst.Eval(handlerJS)
	for i := 0; i < 100; i++ {
		_, _ = inst.Eval(input(i))
	}
	calls := make([]time.Duration, 0, n)
	for i := 0; i < n; i++ {
		src := input(i)
		t0 := time.Now()
		if _, err := inst.Eval(src); err != nil {
			panic(err)
		}
		calls = append(calls, time.Since(t0))
	}
	fmt.Printf("%s fresh-runtime n=%d p50=%v p95=%v | handler n=%d p50=%v p95=%v p99=%v\n",
		engine, len(starts), pct(starts, .5), pct(starts, .95), n, pct(calls, .5), pct(calls, .95), pct(calls, .99))
}
