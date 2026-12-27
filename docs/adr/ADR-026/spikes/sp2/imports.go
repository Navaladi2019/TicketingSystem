package main

import (
	_ "embed"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/fastschema/qjs"
)

const importLimitMs = 5000

// allowedGlobals lists every object and function that may be reachable from
// globalThis: what the engine as shipped has after its three modules and the
// timers are taken away. "sp2 imports -write" makes it, on that engine.
//
//go:embed allowed-globals.txt
var allowedGlobals string

// describeJS lists everything a namespace offers, two levels deep, so that the
// methods of objects such as std.in are listed too.
const describeJS = `
function kind(v){ return v===null ? 'null' : typeof v==='function' ? 'function/'+v.length : typeof v==='object' ? 'object' : typeof v+' '+String(v).slice(0,40); }
function names(o){ return Object.getOwnPropertyNames(o).sort(); }
function describe(ns){
  const out=[];
  for (const n of names(ns)) {
    let v; try { v=ns[n]; } catch(e) { out.push(n+': throws '+e); continue; }
    out.push(n+': '+kind(v));
    if (v && typeof v==='object') {
      for (const m of names(v)) out.push('  '+n+'.'+m+': '+kind(v[m]));
      const p=Object.getPrototypeOf(v);
      if (p && p!==Object.prototype) for (const m of names(p)) out.push('  '+n+'.<proto>.'+m+': '+typeof Object.getOwnPropertyDescriptor(p,m).value);
    }
  }
  return out;
}
`

// walkJS visits every object reachable from globalThis, also through getters
// and prototypes. It is the probe of the Security & Multi-Tenancy Reviewer
// (TICK-1749), breadth first so that each object has a stable shortest path.
// hits are functions that belong to a module, found by identity.
const walkJS = `
const own = new Set();
for (const n of ['os','std','bjson']) { const m=globalThis[n]; if (m) for (const k of Object.keys(m)) if (typeof m[k]==='function') own.add(m[k]); }
delete globalThis.os; delete globalThis.std; delete globalThis.bjson;
const seen=new Set(), paths=[], hits=[], queue=[[globalThis,'globalThis']];
for (let i=0; i<queue.length; i++) {
  const [o,p]=queue[i];
  if (o===null || (typeof o!=='object' && typeof o!=='function') || seen.has(o)) continue;
  if (o===own || o===seen || o===paths || o===hits || o===queue) continue;
  seen.add(o); paths.push(p); if (own.has(o)) hits.push(p);
  queue.push([Object.getPrototypeOf(o), p+'.__proto__']);
  for (const k of Reflect.ownKeys(o)) {
    let d; try { d=Object.getOwnPropertyDescriptor(o,k); } catch { continue }
    if (d) for (const f of ['value','get','set']) if (d[f]) queue.push([d[f], p+'.'+String(k)+(f==='value'?'':'<'+f+'>')]);
  }
}
export default JSON.stringify({paths: paths.sort(), hits: hits.sort(), meta: Reflect.ownKeys(import.meta).map(String)});
`

var timers = []string{"setTimeout", "setInterval", "clearTimeout", "clearInterval"}

type route struct {
	name, src string
	module    bool
}

// routes are the ways to reach one module: every spelling through import(), and
// the two that the engine opens through the other forms.
func routes(mod string) []route {
	show := `globalThis.R = JSON.stringify(describe(m))`
	dynamic := func(call string) string {
		return describeJS + call + `.then(m=>{` + show + `}).catch(e=>{ globalThis.E = String(e) })`
	}
	var out []route
	for _, spec := range []string{"qjs:" + mod, "./qjs:" + mod, "./x/../qjs:" + mod, "/qjs:" + mod, "QJS:" + mod, "qjs:" + mod + ".js", mod, "./" + mod} {
		out = append(out, route{name: "import('" + spec + "')", src: dynamic(`import('` + spec + `')`)})
	}
	for _, spec := range []string{"qjs:" + mod, "./qjs:" + mod} {
		out = append(out,
			route{name: "static import '" + spec + "'", src: `import * as m from '` + spec + `';` + describeJS + show, module: true},
			route{name: "new Function, '" + spec + "'", src: dynamic(`new Function("return import('` + spec + `')")()`)},
			route{name: "globals deleted, '" + spec + "'", src: `delete globalThis.std; delete globalThis.os; delete globalThis.bjson;` + dynamic(`import('`+spec+`')`)})
	}
	return append(out,
		route{name: "import as JSON", src: dynamic(`import('qjs:` + mod + `', {with:{type:'json'}})`)},
		route{name: "global " + mod, src: describeJS + `{ const m=globalThis['` + mod + `']; if (m===undefined) throw new Error('no such global'); ` + show + ` }`})
}

func runRoute(r route) ([]string, error) {
	rt, err := newEngine(importLimitMs)
	must(err)
	defer rt.Close()
	var flags []qjs.EvalOptionFunc
	if r.module {
		flags = append(flags, qjs.TypeModule())
	}
	if _, err := eval(rt, r.src, flags...); err != nil {
		return nil, err
	}
	out, err := eval(rt, `globalThis.R || 'refused: ' + globalThis.E`)
	if err != nil {
		return nil, err
	}
	if reason, refused := strings.CutPrefix(out, "refused: "); refused {
		return nil, fmt.Errorf("%s", reason)
	}
	var list []string
	return list, json.Unmarshal([]byte(out), &list)
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// evalFresh runs one script in a runtime of its own and returns text either way.
func evalFresh(src string, flags ...qjs.EvalOptionFunc) string {
	rt, err := newEngine(importLimitMs)
	must(err)
	defer rt.Close()
	out, err := eval(rt, src, flags...)
	if err != nil {
		return "error: " + oneLine(err.Error())
	}
	return out
}

type walked struct {
	Paths []string `json:"paths"`
	Hits  []string `json:"hits"`
	Meta  []string `json:"meta"`
}

func walkGlobals() walked {
	var w walked
	out := evalFresh(walkJS, qjs.TypeModule())
	if err := json.Unmarshal([]byte(out), &w); err != nil {
		panic(out)
	}
	return w
}

// suppliedBytecode is a harmless compiled script ("41+1") as a JS array. App
// code can carry any bytes, so it doesn't need bjson.write to make bytecode.
func suppliedBytecode() string {
	rt, err := newEngine(importLimitMs)
	must(err)
	defer rt.Close()
	code, err := rt.Compile("x.js", qjs.Code("41+1"))
	must(err)
	return strings.ReplaceAll(fmt.Sprint(code), " ", ",")
}

// importsMain is step 1 of TICK-1749. Exit code 1 means the check failed.
func importsMain(args []string) {
	fs := flag.NewFlagSet("imports", flag.ExitOnError)
	write := fs.Bool("write", false, "print allowed-globals.txt instead (engine as shipped)")
	must(fs.Parse(args))
	if *write {
		w := walkGlobals()
		// The reference is only valid if the timers are all that is left.
		if want := []string{"globalThis.clearInterval", "globalThis.clearTimeout", "globalThis.setInterval", "globalThis.setTimeout"}; !slices.Equal(w.Hits, want) {
			panic(fmt.Sprint("more than the timers is left: ", w.Hits))
		}
		for _, p := range w.Paths {
			if !slices.ContainsFunc(timers, func(t string) bool {
				return p == "globalThis."+t || strings.HasPrefix(p, "globalThis."+t+".")
			}) {
				fmt.Println(p)
			}
		}
		return
	}

	must(os.Setenv("SP2_PROBE_SECRET", "visible"))
	open, tried := 0, 0
	for _, mod := range []string{"os", "std", "bjson"} {
		fmt.Printf("== %s\n", mod)
		first := ""
		for _, r := range routes(mod) {
			tried++
			list, err := runRoute(r)
			if err != nil {
				fmt.Printf("REFUSED  %-36s %s\n", r.name, oneLine(err.Error()))
				continue
			}
			open++
			text := strings.Join(list, "\n    ")
			if text == first {
				fmt.Printf("OPEN     %-36s same list, %d entries\n", r.name, len(list))
				continue
			}
			first = text
			fmt.Printf("OPEN     %-36s %d entries\n    %s\n", r.name, len(list), text)
		}
	}

	fmt.Println("== what the modules give, through the globals")
	for _, p := range []struct{ name, src string }{
		{"std.getenv of a variable that is set", `String(std.getenv('SP2_PROBE_SECRET'))`},
		{"std.getenviron", `JSON.stringify(std.getenviron())`},
		{"std.loadFile /etc/passwd", `String(std.loadFile('/etc/passwd'))`},
		{"os.open /tmp/x for writing", `String(os.open('/tmp/x', os.O_RDWR|os.O_CREAT, 0o600))`},
		{"bjson.read of supplied bytecode", `const b=new Uint8Array(` + suppliedBytecode() + `).buffer; 'accepted: '+typeof bjson.read(b,0,b.byteLength,bjson.READ_OBJ_BYTECODE)`},
		{"the same bytes without the flag", `const b=new Uint8Array(` + suppliedBytecode() + `).buffer; 'accepted: '+typeof bjson.read(b,0,b.byteLength,0)`},
		{"bjson.read of a regex, no flag", `const b=bjson.write(/a(b)c/,0); 'accepted, and runs: '+bjson.read(b,0,b.byteLength,0).exec('xabc')`},
	} {
		fmt.Printf("%-40s %s\n", p.name, evalFresh(p.src))
	}

	fmt.Println("== timers and Atomics")
	defined := 0
	for _, name := range append(slices.Clone(timers), "Atomics") {
		kind := evalFresh("typeof " + name)
		if kind != "undefined" {
			defined++
		}
		fmt.Printf("%-40s %s\n", "typeof "+name, kind)
	}

	fmt.Println("== everything reachable from globalThis")
	w := walkGlobals()
	allowed := strings.Split(strings.TrimSpace(allowedGlobals), "\n")
	var extra []string
	for _, p := range w.Paths {
		if !slices.Contains(allowed, p) {
			extra = append(extra, p)
		}
	}
	fmt.Printf("%d objects, import.meta has %v\nfrom the modules, by identity: %v\nnot in allowed-globals.txt: %v\n", len(w.Paths), w.Meta, w.Hits, extra)

	verdict(open == 0 && defined == 0 && len(w.Hits) == 0 && len(extra) == 0,
		"import check: %d of %d routes open, %d of 5 timers and Atomics defined, %d functions of the modules and %d unknown objects reachable",
		open, tried, defined, len(w.Hits), len(extra))
}

// sleepsMain: does the engine ever sleep for an app? It needs a build with the
// hook of TICK-705's patch. Here the hook only writes down each sleep and then
// sleeps as asked, so the engine behaves as it does without that patch.
func sleepsMain(args []string) {
	control := len(args) > 0 && args[0] == "control"
	cases := []script{
		{"await in a module", `await new Promise(() => {})`},
		{"await in an async function", `(async () => { await new Promise(() => {}) })()`},
	}
	if control { // the engine as shipped: the hook has to see a long sleep
		cases = []script{{"os.sleep(20)", `os.sleep(20); await new Promise(() => {})`}}
	}
	for _, c := range cases {
		if !recordSleeps {
			panic("this build has no sleep hook")
		}
		sleeps = nil
		rt, err := newEngine(turnLimitMs)
		must(err)
		var flags []qjs.EvalOptionFunc
		if strings.HasPrefix(c.src, "await") || control {
			flags = append(flags, qjs.TypeModule())
		}
		took, out, err := timedEval(rt, c.src, flags...)
		longest := int64(0)
		if len(sleeps) > 0 {
			longest = slices.Max(sleeps)
		}
		fmt.Printf("%s: %d sleeps, longest asked for %.3f ms, ended after %.1f ms with %q %v\n",
			c.name, len(sleeps), float64(longest)/1e6, ms(took), out, err)
		rt.Close()
		stopped := err != nil && strings.Contains(err.Error(), "interrupted")
		if control {
			verdict(longest >= 20e6, "sleep control: the hook sees the 20 ms sleep")
			continue
		}
		verdict(stopped && longest <= 1e6, "%s: no sleep longer than 1 ms, and the engine stopped by itself at the limit", c.name)
	}
}
