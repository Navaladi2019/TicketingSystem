# Can app code be compiled first and run later?

**Yes, without `qjs.Bytecode`. But an app can make its code run while it is being compiled.** Solution Architect, 2027-01-01, TICK-1749. It tests behaviour, not speed.

| Case | Result ([output](#output)) |
|---|---|
| `new Function(source)` in one call from Go, the function's call in a second one | The first call compiles and runs nothing. The second runs the app |
| The same, with an app that starts with `});` and so closes the function early | **Its code runs during the first call** |
| The same, with a syntax error | Refused in the first call |
| `Load`, which compiles a JavaScript module | Runs nothing. qjs v0.0.7 offers Go no call that runs the loaded module afterwards (read in `eval.go` and `eval.c`) |

**Versions:** qjs v0.0.7 as shipped, wazero v1.9.0, `golang:1.27.5-bookworm`. The patch from SP-2 doesn't touch this code, but the probe wasn't run with it.

**Run it:** save the two files below as `main.go` and `go.mod` in an empty folder, then `go mod tidy` and `go run .` in that image.

## Output

```text
new Function, normal app                     after compile: ran=no | after run: ran=yes err=<nil>
new Function, app closes the function early  after compile: ran=yes, while compiling | after run: ran=yes, while compiling err=<nil>
new Function, syntax error                   after compile: ran=no | compile refused err=SyntaxError: 'let' is not a valid lexical identifier
    at <input>:3:5
    at Function (native)
    at <eval> (a.js:1:31)

Load (module), does it run the code          after Load: ran=no err=<nil>
```

## `main.go`

```go
package main

import (
	"fmt"
	"io"

	"github.com/fastschema/qjs"
)

func try(name string, f func(*qjs.Runtime) (string, error)) {
	defer func() {
		if r := recover(); r != nil {
			fmt.Printf("%-44s panic: %v\n", name, r)
		}
	}()
	rt, err := qjs.New(qjs.Option{MemoryLimit: 64 << 20, MaxExecutionTime: 2000, DisableFilesystem: true, Stdout: io.Discard, Stderr: io.Discard})
	if err != nil {
		fmt.Println(name, "new:", err)
		return
	}
	defer rt.Close()
	out, err := f(rt)
	fmt.Printf("%-44s %s err=%v\n", name, out, err)
}

func ev(rt *qjs.Runtime, src string) (string, error) {
	v, err := rt.Eval("a.js", qjs.Code(src))
	if err != nil {
		return "", err
	}
	defer v.Free()
	return v.String(), nil
}

// two evaluations: the first only compiles, the second runs the app
func twoSteps(app, compile string) func(*qjs.Runtime) (string, error) {
	return func(rt *qjs.Runtime) (string, error) {
		if _, err := ev(rt, fmt.Sprintf("globalThis.ran='no'; globalThis.src=%q; 0", app)); err != nil {
			return "", err
		}
		_, cerr := ev(rt, compile)
		after, err := ev(rt, "ran")
		if err != nil {
			return "", err
		}
		if cerr != nil {
			return "after compile: ran=" + after + " | compile refused", cerr
		}
		if _, err = ev(rt, "app(); 0"); err != nil {
			return "after compile: ran=" + after, err
		}
		end, err := ev(rt, "ran")
		return "after compile: ran=" + after + " | after run: ran=" + end, err
	}
}

func main() {
	const nf = "globalThis.app = new Function(src); 0"
	try("new Function, normal app", twoSteps("globalThis.ran='yes'", nf))
	try("new Function, app closes the function early", twoSteps("}); globalThis.ran='yes, while compiling'; (function(){", nf))
	try("new Function, syntax error", twoSteps("let let = 1", nf))
	try("Load (module), does it run the code", func(rt *qjs.Runtime) (string, error) {
		if _, err := ev(rt, "globalThis.ran='no'; 0"); err != nil {
			return "", err
		}
		v, err := rt.Load("m.js", qjs.Code("globalThis.ran='yes'; export default 1"))
		if err != nil {
			return "", err
		}
		defer v.Free()
		s, err := ev(rt, "ran")
		return "after Load: ran=" + s, err
	})
}
```

## `go.mod`

```text
module probe

go 1.27.5

require github.com/fastschema/qjs v0.0.7

require github.com/tetratelabs/wazero v1.9.0 // indirect
```
