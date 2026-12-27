package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strconv"
	"time"
)

// turn and answer are the only messages between supervisor and child, one JSON
// line each, on file descriptors 3 (in) and 4 (out).
type turn struct {
	Code string `json:"code"`
}

type answer struct {
	Ready bool    `json:"ready,omitempty"`
	Out   string  `json:"out,omitempty"`
	Err   string  `json:"err,omitempty"`
	Ms    float64 `json:"ms,omitempty"` // the child's own time: diagnosis only, it could lie
	// Memory is the size of the engine's own memory in MiB, for diagnosis.
	Memory float64 `json:"engine_mib,omitempty"`
}

func ms(d time.Duration) float64 { return float64(d.Microseconds()) / 1000 }

// childSetup runs before any app code. A process may always raise its own
// oom_score_adj and lower its own priority.
func childSetup() (*bufio.Reader, *json.Encoder) {
	must(os.WriteFile("/proc/self/oom_score_adj", []byte("1000"), 0))
	must(setNice(0))
	return bufio.NewReader(os.NewFile(3, "in")), json.NewEncoder(os.NewFile(4, "out"))
}

func readTurn(in *bufio.Reader) turn {
	line, err := in.ReadBytes('\n')
	if err == io.EOF {
		os.Exit(0) // the supervisor ended while this child was a spare
	}
	must(err)
	var t turn
	must(json.Unmarshal(line, &t))
	return t
}

// childMain runs one execution. The runtime is created before "ready", so a
// spare is a process with a fresh runtime that has seen no app code.
func childMain(args []string) {
	in, out := childSetup()
	limitMs, err := strconv.Atoi(args[0])
	must(err)
	rt, err := newEngine(limitMs)
	must(err)
	must(out.Encode(answer{Ready: true}))

	t := readTurn(in)
	took, res, err := timedEval(rt, t.Code)
	a := answer{Out: res, Ms: ms(took), Memory: float64(rt.Mem().Size()) / (1 << 20)}
	if err != nil {
		a.Err = fmt.Sprintf("%.200s", err)
	}
	must(out.Encode(a))
	select {} // the supervisor ends this process
}

// warmMain fills the compile cache, once, before the containers start. Children
// only read it: a child that could write it could change the next one's code.
func warmMain([]string) {
	rt, err := newEngine(turnLimitMs)
	must(err)
	rt.Close()
}
