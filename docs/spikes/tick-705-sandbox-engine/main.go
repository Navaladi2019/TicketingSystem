// THROWAWAY SPIKE (TICK-705). Not production code; never import it.
//
// Compares Tier 1 sandbox engines on two hard limits:
//   - a 64 MiB memory cap that stops a runaway allocator without a worker OOM;
//   - a 50 ms deadline that stops CPU-bound code within 10 ms of the deadline.
//
// Usage:
//
//	(first: cp go.mod.txt go.mod && cp go.sum.txt go.sum)
//	go run . all  [engines...]         run every limit case in a child process each
//	go run . run  <engine> <case>      one case in this process (used by "all")
//	go run . bench <engine> [-n N]     p95 handler + fresh-runtime timings (needs a CPU slot)
//
// Engines: goja, goja-rx, qjs. v8 is kept as engine_v8.go.txt (its build tag would
// break the repo's vet-tags check): copy it to engine_v8.go and build with -tags v8 (CGo).
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"sort"
	"strings"
	"time"
)

const (
	memCap   = 64 << 20
	deadline = 50 * time.Millisecond
	slack    = 10 * time.Millisecond
)

// Opts are the limits and host hooks a sandbox instance gets.
type Opts struct {
	MemLimit int           // bytes; 0 = none
	Deadline time.Duration // per Eval; 0 = none
	Host     func(arg string) string
}

// Inst is one sandbox instance (one runtime / isolate).
type Inst interface {
	Eval(src string) (string, error)
	Close()
}

type Engine func(o Opts) (Inst, error)

var engines = map[string]Engine{}

// Case is one limit probe.
type Case struct {
	Name     string
	Kind     string // "mem" or "cpu"
	Src      string
	Repeat   int
	Deadline time.Duration
}

var cases = []Case{
	// Memory: the deadline is a 3 s safety net, so the memory cap must act first.
	{Name: "mem-loop", Kind: "mem", Deadline: 3 * time.Second,
		Src: `let a=[]; for(;;){ a.push(new Array(1024).fill(a.length)); }`},
	{Name: "mem-string", Kind: "mem", Deadline: 3 * time.Second,
		Src: `let s='x'.repeat(256*1024*1024); s.length`},
	{Name: "mem-buffer", Kind: "mem", Deadline: 3 * time.Second,
		Src: `let b=new Uint8Array(256*1024*1024); b[1]=1; b.length`},
	// CPU: 50 ms deadline, repeated to get a worst case.
	{Name: "cpu-loop", Kind: "cpu", Repeat: 10, Deadline: deadline,
		Src: `for(;;){}`},
	{Name: "cpu-regex", Kind: "cpu", Repeat: 10, Deadline: deadline,
		Src: `/(a+)+$/.test('a'.repeat(34)+'!')`},
	{Name: "cpu-host", Kind: "cpu", Repeat: 3, Deadline: deadline,
		Src: `host('sleep200')`},
}

type Result struct {
	Engine       string    `json:"engine"`
	Case         string    `json:"case"`
	OS           string    `json:"os"`
	Stopped      bool      `json:"stopped"`
	Err          string    `json:"err,omitempty"`
	MaxElapsedMs float64   `json:"max_elapsed_ms"`
	MaxOverMs    float64   `json:"max_over_deadline_ms,omitempty"`
	PeakRSSMiB   float64   `json:"peak_rss_mib"`
	AliveAfter   string    `json:"alive_after"`
	Verdict      string    `json:"verdict"`
	ChildExit    string    `json:"child_exit,omitempty"`
	ElapsedMs    []float64 `json:"elapsed_ms,omitempty"`
	EngineMemMiB float64   `json:"engine_mem_mib,omitempty"` // qjs: wasm linear memory size
}

// memReporter is implemented by engines that can report their own memory.
type memReporter interface{ EngineMem() uint64 }

// timerControl measures how late a plain 50 ms time.AfterFunc fires on this
// host, with no JS engine involved: the floor for any Go-timer-driven deadline.
func timerControl() Result {
	r := Result{Engine: "none", Case: "ctl-timer", OS: runtime.GOOS + "/" + runtime.GOARCH, Stopped: true}
	for i := 0; i < 10; i++ {
		ch := make(chan time.Duration)
		t0 := time.Now()
		time.AfterFunc(deadline, func() { ch <- time.Since(t0) })
		ms := float64((<-ch).Microseconds()) / 1000
		r.ElapsedMs = append(r.ElapsedMs, ms)
		if ms > r.MaxElapsedMs {
			r.MaxElapsedMs = ms
		}
	}
	r.MaxOverMs = r.MaxElapsedMs - 50
	r.Verdict = "control"
	return r
}

func host(arg string) string {
	if arg == "sleep200" {
		time.Sleep(200 * time.Millisecond)
		return "slept"
	}
	return `{"id":` + arg + `,"name":"Owner","team":"ops"}`
}

func runCase(engine string, c Case) Result {
	r := Result{Engine: engine, Case: c.Name, OS: runtime.GOOS + "/" + runtime.GOARCH}
	mk, ok := engines[engine]
	if !ok {
		r.Err, r.Verdict = "engine not built in", "n/a"
		return r
	}
	inst, err := mk(Opts{MemLimit: memCap, Deadline: c.Deadline, Host: host})
	if err != nil {
		r.Err, r.Verdict = "new: "+err.Error(), "fail"
		return r
	}
	defer inst.Close()
	n := c.Repeat
	if n == 0 {
		n = 1
	}
	r.Stopped = true
	for i := 0; i < n; i++ {
		t0 := time.Now()
		_, err := inst.Eval(c.Src)
		el := time.Since(t0)
		ms := float64(el.Microseconds()) / 1000
		r.ElapsedMs = append(r.ElapsedMs, ms)
		if ms > r.MaxElapsedMs {
			r.MaxElapsedMs = ms
		}
		if err == nil {
			r.Stopped = false
		} else {
			r.Err = trim(err.Error())
		}
	}
	if c.Kind == "cpu" {
		r.MaxOverMs = r.MaxElapsedMs - float64(c.Deadline.Milliseconds())
	}
	out, err := inst.Eval(`1+1`)
	if err != nil {
		r.AliveAfter = "error: " + trim(err.Error())
	} else {
		r.AliveAfter = out
	}
	r.PeakRSSMiB = float64(peakRSS()) / (1 << 20)
	if m, ok := inst.(memReporter); ok {
		r.EngineMemMiB = float64(m.EngineMem()) / (1 << 20)
	}
	switch {
	case !r.Stopped:
		r.Verdict = "fail (not stopped)"
	case c.Kind == "cpu" && r.MaxOverMs > float64(slack.Milliseconds()):
		r.Verdict = fmt.Sprintf("fail (%.1f ms over)", r.MaxOverMs)
	case c.Kind == "mem" && strings.Contains(r.Err, "deadline"):
		r.Verdict = "fail (only the deadline stopped it)"
	case c.Kind == "mem" && r.PeakRSSMiB > 64+200:
		r.Verdict = fmt.Sprintf("fail (peak RSS %.0f MiB)", r.PeakRSSMiB)
	default:
		r.Verdict = "pass"
	}
	return r
}

func trim(s string) string {
	s = strings.ReplaceAll(s, "\n", " ")
	if len(s) > 140 {
		s = s[:140] + "..."
	}
	return s
}

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: all [engines] | run <engine> <case> | bench <engine> [-n N]")
		os.Exit(2)
	}
	switch os.Args[1] {
	case "run":
		if os.Args[3] == "ctl-timer" {
			b, _ := json.Marshal(timerControl())
			fmt.Println(string(b))
			return
		}
		for _, c := range cases {
			if c.Name == os.Args[3] {
				b, _ := json.Marshal(runCase(os.Args[2], c))
				fmt.Println(string(b))
				return
			}
		}
		os.Exit(2)
	case "all":
		names := os.Args[2:]
		if len(names) == 0 {
			for n := range engines {
				names = append(names, n)
			}
			sort.Strings(names)
		}
		self, _ := os.Executable()
		fmt.Println(child(self, "none", "ctl-timer"))
		for _, e := range names {
			for _, c := range cases {
				fmt.Println(child(self, e, c.Name))
			}
		}
	case "bench":
		fs := flag.NewFlagSet("bench", flag.ExitOnError)
		n := fs.Int("n", 2000, "iterations")
		_ = fs.Parse(os.Args[3:])
		bench(os.Args[2], *n)
	}
}

// child runs one case in its own process so an OOM or crash kills only the child.
func child(self, e, c string) string {
	cmd := exec.Command(self, "run", e, c)
	cmd.Stderr = os.Stderr
	done := make(chan struct{})
	var out []byte
	var err error
	go func() { out, err = cmd.Output(); close(done) }()
	select {
	case <-done:
	case <-time.After(60 * time.Second):
		_ = cmd.Process.Kill()
		<-done
		err = errors.New("killed by harness after 60 s")
	}
	if err != nil {
		r := Result{Engine: e, Case: c, OS: runtime.GOOS + "/" + runtime.GOARCH,
			Verdict: "fail (worker died)", ChildExit: trim(err.Error() + " " + string(out))}
		b, _ := json.Marshal(r)
		return string(b)
	}
	return strings.TrimSpace(string(out))
}
