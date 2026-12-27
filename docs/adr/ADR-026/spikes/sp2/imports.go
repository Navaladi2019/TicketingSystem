package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/fastschema/qjs"
)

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

const importLimitMs = 2000

// route is one way for app code to reach a built-in module.
type route struct {
	name, src string
	module    bool
}

func routes(mod string) []route {
	short := strings.TrimPrefix(mod, "qjs:")
	show := `globalThis.R = JSON.stringify(describe(m))`
	return []route{
		{name: "dynamic import", src: describeJS + `import('` + mod + `').then(m=>{` + show + `}).catch(e=>{ globalThis.E = String(e) })`},
		{name: "import after deleting the globals", src: describeJS + `delete globalThis.std; delete globalThis.os; delete globalThis.bjson; import('` + mod + `').then(m=>{` + show + `}).catch(e=>{ globalThis.E = String(e) })`},
		{name: "static import in a module", src: `import * as m from '` + mod + `';` + describeJS + show, module: true},
		{name: "import from new Function", src: describeJS + `new Function("return import('` + mod + `')")().then(m=>{` + show + `}).catch(e=>{ globalThis.E = String(e) })`},
		{name: "import without the prefix", src: describeJS + `import('` + short + `').then(m=>{` + show + `}).catch(e=>{ globalThis.E = String(e) })`},
		{name: "global " + short, src: describeJS + `{ const m=globalThis['` + short + `']; if (m===undefined) throw new Error('no such global'); ` + show + ` }`},
	}
}

func runRoute(r route) ([]string, error) {
	rt, err := newEngine(importLimitMs)
	if err != nil {
		return nil, err
	}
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

// importsMain prints step 1 of TICK-1749. Exit code 1 means the check failed.
func importsMain([]string) {
	must(os.Setenv("SP2_PROBE_SECRET", "visible"))
	open := 0
	for _, mod := range []string{"qjs:os", "qjs:std", "qjs:bjson"} {
		fmt.Printf("== %s\n", mod)
		var first string
		for _, r := range routes(mod) {
			list, err := runRoute(r)
			if err != nil {
				fmt.Printf("REFUSED  %-34s %s\n", r.name, strings.ReplaceAll(err.Error(), "\n", " "))
				continue
			}
			open++
			text := strings.Join(list, "\n    ")
			if text == first {
				fmt.Printf("OPEN     %-34s same list, %d entries\n", r.name, len(list))
				continue
			}
			first = text
			fmt.Printf("OPEN     %-34s %d entries\n    %s\n", r.name, len(list), text)
		}
	}

	fmt.Println("== what the open routes give")
	for _, p := range []struct{ name, src string }{
		{"std.getenv of a variable that is set", `String(std.getenv('SP2_PROBE_SECRET'))`},
		{"std.getenviron", `JSON.stringify(std.getenviron())`},
		{"std.loadFile /etc/passwd", `String(std.loadFile('/etc/passwd'))`},
		{"std.tmpfile", `String(std.tmpfile())`},
		{"os.getcwd", `JSON.stringify(os.getcwd())`},
		{"os.open /tmp/x for writing", `String(os.open('/tmp/x', os.O_RDWR|os.O_CREAT, 0o600))`},
		{"os.now", `typeof os.now()`},
		{"new os.Worker", `String(new os.Worker('./x.js'))`},
		{"bjson round trip of data", `JSON.stringify(bjson.read(bjson.write({a:[1,2]}),0,bjson.write({a:[1,2]}).byteLength))`},
		{"bjson.write of a function", `bjson.write(function f(){return 1}, bjson.WRITE_OBJ_BYTECODE).byteLength+' bytes'`},
		{"bjson.read of supplied bytecode", `const b=new Uint8Array(` + suppliedBytecode() + `).buffer; 'accepted: '+typeof bjson.read(b,0,b.byteLength,bjson.READ_OBJ_BYTECODE)`},
		{"the same bytes without the flag", `const b=new Uint8Array(` + suppliedBytecode() + `).buffer; 'accepted: '+typeof bjson.read(b,0,b.byteLength,0)`},
		{"timers without the modules", `typeof setTimeout+' '+typeof setInterval+' '+typeof clearTimeout+' '+typeof clearInterval`},
	} {
		rt, err := newEngine(importLimitMs)
		must(err)
		out, err := eval(rt, p.src)
		if err != nil {
			out = "error: " + strings.ReplaceAll(err.Error(), "\n", " ")
		}
		fmt.Printf("%-40s %s\n", p.name, out)
		rt.Close()
	}

	// Every global that is not in the ECMAScript standard, whatever its name.
	rt, err := newEngine(importLimitMs)
	must(err)
	defer rt.Close()
	out, err := eval(rt, `Object.getOwnPropertyNames(globalThis).sort().join(' ')`)
	must(err)
	fmt.Printf("== all globals\n%s\n", out)
	fmt.Printf("== %d open routes\n", open)
	if open > 0 {
		os.Exit(1)
	}
}
