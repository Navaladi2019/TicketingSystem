// THROWAWAY SPIKE (TICK-705 review round). ADR-023 D9: the engine runs in its
// own program and container, never inside nava-worker. This file models that:
//
//	engine  child process: one fresh qjs runtime per request, JSON lines on stdin/stdout
//	serve   supervisor in the engine container: TCP front, forwards each request to an
//	        engine child, kills the child when a call overruns (the backstop) and
//	        switches to a pre-warmed spare child
//	client  the caller (worker side): measures the full round trip over TCP
//	conc    N mem-loop scripts at once in one process (container sizing)
package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

type procReq struct {
	Src string `json:"src"`
}

type procResp struct {
	Out       string  `json:"out,omitempty"`
	Err       string  `json:"err,omitempty"`
	EngineMs  float64 `json:"engine_ms,omitempty"` // runtime start + eval, inside the child
	HeldMs    float64 `json:"held_ms,omitempty"`   // dispatch to answer, at the supervisor
	Killed    bool    `json:"killed,omitempty"`
	SpareWait float64 `json:"spare_wait_ms,omitempty"`    // time the next call waited for a spare
	Started   bool    `json:"started,omitempty"`          // child marker: eval begins
	OverMs    float64 `json:"over_deadline_ms,omitempty"` // eval start to answer, minus the deadline
}

func ms(d time.Duration) float64 { return float64(d.Microseconds()) / 1000 }

// engineMain: the engine child. Stdout carries only the protocol; guest output
// goes to the capped writer inside the qjs adapter.
func engineMain() {
	in := bufio.NewScanner(os.Stdin)
	in.Buffer(make([]byte, 1<<20), 1<<20)
	enc := json.NewEncoder(os.Stdout)
	for in.Scan() {
		var rq procReq
		var rs procResp
		if err := json.Unmarshal(in.Bytes(), &rq); err != nil {
			rs.Err = "bad request"
		} else {
			t0 := time.Now()
			inst, err := newQJS(Opts{MemLimit: memCap, Deadline: deadline, Host: host})
			if err != nil {
				rs.Err = "new: " + err.Error()
			} else {
				// Tell the supervisor the script starts now: its backstop
				// counts from here, not from dispatch (runtime start excluded).
				_ = enc.Encode(procResp{Started: true})
				rs.Out, err = inst.Eval(rq.Src)
				if err != nil {
					rs.Err = trim(err.Error())
				}
				inst.Close()
			}
			rs.EngineMs = ms(time.Since(t0))
		}
		_ = enc.Encode(rs)
	}
}

type engineChild struct {
	cmd  *exec.Cmd
	in   io.WriteCloser
	resp chan []byte
}

func startChild(self string) (*engineChild, error) {
	cmd := exec.Command(self, "engine")
	cmd.Stderr = os.Stderr
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	c := &engineChild{cmd: cmd, in: in, resp: make(chan []byte, 1)}
	go func() {
		sc := bufio.NewScanner(out)
		sc.Buffer(make([]byte, 1<<20), 1<<20)
		for sc.Scan() {
			c.resp <- append([]byte(nil), sc.Bytes()...)
		}
		close(c.resp)
	}()
	// Warm it: the first runtime in a process compiles qjs.wasm.
	if _, _, err := c.call(`{"src":"1"}`, 30*time.Second); err != nil {
		return nil, err
	}
	return c, nil
}

// call sends one request. It waits up to 30 s for the "started" marker (runtime
// start), then up to limit for the answer, and returns when the eval started.
func (c *engineChild) call(line string, limit time.Duration) ([]byte, time.Time, error) {
	if _, err := io.WriteString(c.in, line+"\n"); err != nil {
		return nil, time.Time{}, err
	}
	var started time.Time
	wait := 30 * time.Second
	for {
		select {
		case b, ok := <-c.resp:
			if !ok {
				return nil, started, fmt.Errorf("engine exited")
			}
			var m procResp
			if json.Unmarshal(b, &m) == nil && m.Started {
				started, wait = time.Now(), limit
				continue
			}
			return b, started, nil
		case <-time.After(wait):
			return nil, started, errOverrun
		}
	}
}

var errOverrun = fmt.Errorf("overrun")

func (c *engineChild) kill() { _ = c.cmd.Process.Kill(); _ = c.cmd.Wait() }

func serveMain(args []string) {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	addr := fs.String("addr", ":9000", "listen address")
	grace := fs.Duration("backstop", 8*time.Millisecond, "kill a call this long after the deadline (counted from eval start)")
	_ = fs.Parse(args)
	self, _ := os.Executable()

	t0 := time.Now()
	cur, err := startChild(self)
	if err != nil {
		panic(err)
	}
	fmt.Fprintf(os.Stderr, "serve: engine child ready in %.1f ms\n", ms(time.Since(t0)))
	spare := make(chan *engineChild, 1)
	refill := func() {
		t := time.Now()
		c, err := startChild(self)
		if err != nil {
			panic(err)
		}
		fmt.Fprintf(os.Stderr, "serve: spare child ready in %.1f ms\n", ms(time.Since(t)))
		spare <- c
	}
	go refill()

	var mu sync.Mutex // one call at a time per supervisor
	handle := func(line string) procResp {
		mu.Lock()
		defer mu.Unlock()
		var rs procResp
		t := time.Now()
		b, started, err := cur.call(line, deadline+*grace)
		rs.HeldMs = ms(time.Since(t))
		over := func() {
			if !started.IsZero() {
				rs.OverMs = ms(time.Since(started)) - ms(deadline)
			}
		}
		switch {
		case err == errOverrun || (err != nil && strings.Contains(err.Error(), "exited")):
			cur.kill()
			rs.Killed = true
			rs.HeldMs = ms(time.Since(t))
			over()
			rs.Err = "killed by supervisor: " + err.Error()
			w := time.Now()
			cur = <-spare
			rs.SpareWait = ms(time.Since(w))
			go refill()
		case err != nil:
			rs.Err = err.Error()
		default:
			_ = json.Unmarshal(b, &rs)
			rs.HeldMs = ms(time.Since(t))
			over()
		}
		return rs
	}

	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		panic(err)
	}
	for {
		conn, err := ln.Accept()
		if err != nil {
			continue
		}
		go func(conn net.Conn) {
			defer conn.Close()
			sc := bufio.NewScanner(conn)
			sc.Buffer(make([]byte, 1<<20), 1<<20)
			enc := json.NewEncoder(conn)
			for sc.Scan() {
				_ = enc.Encode(handle(sc.Text()))
			}
		}(conn)
	}
}

func clientMain(args []string) {
	fs := flag.NewFlagSet("client", flag.ExitOnError)
	addr := fs.String("addr", "localhost:9000", "supervisor address")
	n := fs.Int("n", 2000, "handler calls")
	reps := fs.Int("reps", 5, "runs per escape case")
	_ = fs.Parse(args)
	var conn net.Conn
	var err error
	for i := 0; i < 1200; i++ { // wait for the supervisor (up to 120 s)
		if conn, err = net.Dial("tcp", *addr); err == nil {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if err != nil {
		panic(err)
	}
	sc := bufio.NewScanner(conn)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	call := func(src string) (procResp, time.Duration) {
		b, _ := json.Marshal(procReq{Src: src})
		t := time.Now()
		_, _ = conn.Write(append(b, '\n'))
		var rs procResp
		if sc.Scan() {
			_ = json.Unmarshal(sc.Bytes(), &rs)
		}
		return rs, time.Since(t)
	}
	report := func(name string, k int, src func(int) string) {
		for i := 0; i < 50; i++ { // warm-up
			call(src(i))
		}
		rt := make([]time.Duration, 0, k)
		eng := make([]time.Duration, 0, k)
		errs := 0
		for i := 0; i < k; i++ {
			rs, d := call(src(i))
			if rs.Err != "" {
				errs++
			}
			rt = append(rt, d)
			eng = append(eng, time.Duration(rs.EngineMs*1e6))
		}
		fmt.Printf(`{"client":%q,"n":%d,"errors":%d,"roundtrip_p50_ms":%.3f,"roundtrip_p95_ms":%.3f,"roundtrip_p99_ms":%.3f,"engine_p50_ms":%.3f,"engine_p95_ms":%.3f}`+"\n",
			name, k, errs, ms(pct(rt, .5)), ms(pct(rt, .95)), ms(pct(rt, .99)), ms(pct(eng, .5)), ms(pct(eng, .95)))
	}
	report("noop (fresh runtime + `1`)", *n/4, func(int) string { return "1" })
	report("handler (fresh runtime + load + 50-field map + host call)", *n, func(i int) string { return handlerJS + ";" + input(i) })

	escapes := []struct{ name, src string }{
		{"os.sleep(2000)", `os.sleep(2000); 'slept'`},
		{"for(;;) os.sleep(2000)", `for(;;) os.sleep(2000)`},
		{"import('qjs:os') sleep", `delete globalThis.os; import('qjs:os').then(m=>{m.sleep(2000)}); 'x'`},
		{"host('sleep200')", `host('sleep200')`},
		{"for(;;){}", `for(;;){}`},
		{"std.exit(3)", `std.exit(3)`},
	}
	for _, e := range escapes {
		for i := 0; i < *reps; i++ {
			rs, d := call(e.src)
			after, d2 := call("1")
			fmt.Printf(`{"client":"escape","case":%q,"roundtrip_ms":%.1f,"held_ms":%.1f,"over_deadline_ms":%.1f,"killed":%v,"spare_wait_ms":%.1f,"err":%q,"out":%q,"next_call_ms":%.1f,"next_ok":%v}`+"\n",
				e.name, ms(d), rs.HeldMs, rs.OverMs, rs.Killed, rs.SpareWait, trim(rs.Err), trim(rs.Out), ms(d2), after.Err == "" && after.Out == "1")
		}
	}
}

// concMain runs N mem-loop scripts at once, each in its own fresh runtime, in
// this one process, to size the engine container (review item 3).
func concMain(args []string) {
	fs := flag.NewFlagSet("conc", flag.ExitOnError)
	n := fs.Int("n", 1, "concurrent scripts")
	_ = fs.Parse(args)
	var wg sync.WaitGroup
	errs := make([]string, *n)
	start := make(chan struct{})
	for i := 0; i < *n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			inst, err := newQJS(Opts{MemLimit: memCap, Deadline: 3 * time.Second, Host: host})
			if err != nil {
				errs[i] = "new: " + err.Error()
				return
			}
			defer inst.Close()
			<-start
			_, err = inst.Eval(cases[0].Src) // mem-loop
			if err != nil {
				errs[i] = trim(err.Error())
			}
		}(i)
	}
	t := time.Now()
	close(start)
	wg.Wait()
	stopped := 0
	for _, e := range errs {
		if strings.Contains(e, "out of memory") {
			stopped++
		}
	}
	b, _ := json.Marshal(map[string]any{
		"conc": *n, "gomemlimit": os.Getenv("GOMEMLIMIT"), "stopped_by_cap": stopped,
		"elapsed_ms": ms(time.Since(t)), "peak_rss_mib": float64(peakRSS()) / (1 << 20), "errs": errs,
	})
	fmt.Println(string(b))
}
