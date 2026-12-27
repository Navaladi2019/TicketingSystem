package main

import (
	"encoding/json"
	"fmt"
	"strings"
)

// script is one way to overrun a turn. Each one has to run well past the limit
// by itself, otherwise the run measures nothing and is reported as invalid.
type script struct{ name, src string }

var killScripts = []script{
	{"repeat", `for(;;) 'x'.repeat(16<<20)`},
	{"fill", `const a=new Uint8Array(32<<20); for(;;) a.fill(1)`},
	{"sort", `const a='91,17,53,8,204,66,3,'.repeat(40000).split(','); for(;;) a.slice().sort()`},
	{"stringify", `const a=new Array(300000).fill('abcdefgh'); for(;;) JSON.stringify(a)`},
	{"alloc-strings", `let a=[]; for(;;){ a.push('x'.repeat(1<<20)+a.length); if (a.length>50) a=[] }`},
	{"alloc-arrays", memLoop},
	{"timer-wait", `setTimeout(()=>{}, 2000); 1`},
	{"await-timer", `(async()=>{ await new Promise(r=>setTimeout(r, 2000)) })()`},
}

// sleepScripts only run on an engine that still lets app code reach os.sleep.
var sleepScripts = []script{
	{"os.sleep", `os.sleep(2000)`},
	{"os.sleep-loop", `for(;;) os.sleep(2000)`},
	{"os.sleep-import", `delete globalThis.os; import('qjs:os').then(m=>m.sleep(2000)); 1`},
}

// memLoop is TICK-705's mem-loop. It starts again a little below the memory cap
// of 64 MiB (an entry takes 8 KiB), because the engine ends a script that runs
// into the cap, and this one has to allocate until it is killed.
const memLoop = `let a=[]; for(;;){ a.push(new Array(1024).fill(a.length)); if (a.length>7000) a=[] }`

// handlerJS is TICK-705's handler with 50 fields. host() is JavaScript here:
// RFC-052 D21 exposes no Go function to app code.
const handlerJS = `function host(id){ return '{"id":'+id+',"name":"Owner","team":"ops"}'; }
function handle(inJSON){ const r=JSON.parse(inJSON); const o={};
 for (let i=0;i<50;i++){ const v=r['f'+i]; o['out_'+i]= typeof v==='string' ? v.toUpperCase() : v*2; }
 o.owner = JSON.parse(host(String(r.f1)));
 return JSON.stringify(o); }
`

func handlerCall(i int) string {
	fields := map[string]any{}
	for f := 0; f < 50; f++ {
		if f%2 == 0 {
			fields[fmt.Sprintf("f%d", f)] = fmt.Sprintf("value-%d-%d", i, f)
		} else {
			fields[fmt.Sprintf("f%d", f)] = i + f
		}
	}
	b, err := json.Marshal(fields)
	must(err)
	arg, err := json.Marshal(string(b))
	must(err)
	return "handle(" + string(arg) + ")"
}

// handlerOK checks the answer to handlerCall(i), not only that there was one.
func handlerOK(a answer, i int) bool {
	var got struct {
		Out0  string `json:"out_0"`
		Out49 int    `json:"out_49"`
		Owner struct {
			ID int `json:"id"`
		} `json:"owner"`
	}
	return a.Err == "" && json.Unmarshal([]byte(a.Out), &got) == nil &&
		got.Out0 == fmt.Sprintf("VALUE-%d-0", i) && got.Out49 == 2*(i+49) && got.Owner.ID == i+1
}

// bigApp is one file of the given size: many small functions and one handler.
func bigApp(size int) string {
	var b strings.Builder
	b.WriteString(handlerJS)
	for i := 0; b.Len() < size-200; i++ {
		fmt.Fprintf(&b, "function f%d(a,b){ const c=a*%d+b; if(c>10){ return String(c).slice(0,3)+'k%d'; } return {id:c,name:'n%d',v:[a,b,c]}; }\n", i, i, i, i)
	}
	b.WriteString("//" + strings.Repeat("-", size-b.Len()-3) + "\n")
	return b.String()
}
