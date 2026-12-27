// THROWAWAY SPIKE (TICK-1749, SP-2 of ADR-026). Not production code; never import it.
// README.md says what each command measures and how to run it.
package main

import (
	"fmt"
	"os"
	"runtime"
)

var commands = map[string]func(args []string){
	"imports": importsMain,
	"sleeps":  sleepsMain,
	"warm":    warmMain,
	"certs":   certsMain,
	"kill":    killMain,
	"mem":     memMain,
	"load":    loadMain,
	"app":     appMain,
	"left":    leftMain,
	"race":    raceMain,
	"serve":   serveMain,
	"client":  clientMain,
	// started by the supervisor
	"child":         childMain,
	"hostile":       hostileMain,
	"hostile-fork":  hostileForkMain,
	"hostile-stay":  hostileStayMain,
	"hostile-leap":  hostileLeapMain,
	"hostile-flood": hostileFloodMain,
	"inspect":       inspectMain,
}

var exitCode int

func init() { runtime.LockOSThread() }

func main() {
	if len(os.Args) > 1 {
		if run, ok := commands[os.Args[1]]; ok {
			// Not on the main thread, which init keeps for itself: sweep changes
			// the user of the thread it runs on and throws that thread away.
			done := make(chan struct{})
			go func() { run(os.Args[2:]); close(done) }()
			<-done
			os.Exit(exitCode)
		}
	}
	fmt.Fprintln(os.Stderr, "usage: see README.md")
	os.Exit(2)
}

func must(err error) {
	if err != nil {
		panic(err)
	}
}
