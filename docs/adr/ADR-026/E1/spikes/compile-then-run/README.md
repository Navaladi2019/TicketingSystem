# Can app code be compiled first and run later?

**Yes, without `qjs.Bytecode`. But an app can make its code run while it is being compiled.** Solution Architect, 2027-01-01, TICK-1749. It tests behaviour, not speed.

| Case | Result ([output](output.txt)) |
|---|---|
| `new Function(source)` in one call from Go, the function's call in a second one | The first call compiles and runs nothing. The second runs the app |
| The same, with an app that starts with `});` and so closes the function early | **Its code runs during the first call** |
| The same, with a syntax error | Refused in the first call |
| `Load`, which compiles a JavaScript module | Runs nothing. qjs v0.0.7 offers Go no call that runs the loaded module afterwards (read in `eval.go` and `eval.c`) |

**Versions:** qjs v0.0.7 as shipped, wazero v1.9.0, `golang:1.27.5-bookworm`. The patch from SP-2 doesn't touch this code, but the probe wasn't run with it.

**Run it:** copy `main.go.txt` and `go.mod.txt` to an empty folder without the `.txt`, then `go mod tidy` and `go run .` in that image.
