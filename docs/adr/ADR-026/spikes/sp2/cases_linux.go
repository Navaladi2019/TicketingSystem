package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Every command prints one JSON line per run and ends with lines that start
// with RESULT. Exit code 1 means a pass line was missed, so run.sh can go on to
// the fallback.

func emit(v any) {
	b, err := json.Marshal(v)
	must(err)
	fmt.Println(string(b))
}

func verdict(pass bool, format string, args ...any) {
	word := "PASS"
	if !pass {
		word = "MISS"
	}
	fmt.Printf("RESULT %s %s\n", word, fmt.Sprintf(format, args...))
	if !pass {
		exitCode = 1
	}
}

// pct is the nearest-rank percentile.
func pct(d []time.Duration, p int) time.Duration {
	if len(d) == 0 {
		return 0
	}
	s := slices.Sorted(slices.Values(d))
	return s[(len(s)*p+99)/100-1]
}

func summary(d []time.Duration) string {
	return fmt.Sprintf("n=%d p50=%.2f p95=%.2f p99=%.2f max=%.2f ms", len(d), ms(pct(d, 50)), ms(pct(d, 95)), ms(pct(d, 99)), ms(pct(d, 100)))
}

// throttled is how often and how long the container's CPU limit has paused it.
// A pause delays the kill, so it explains a miss.
func throttled() (times, usec int) {
	for _, path := range []string{"/sys/fs/cgroup/cpu.stat", "/sys/fs/cgroup/cpu/cpu.stat"} {
		b, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		for _, l := range strings.Split(string(b), "\n") {
			f := strings.Fields(l)
			if len(f) != 2 {
				continue
			}
			v, _ := strconv.Atoi(f[1])
			switch f[0] {
			case "nr_throttled":
				times = v
			case "throttled_usec":
				usec = v
			case "throttled_time": // cgroup v1, in nanoseconds
				usec = v / 1000
			}
		}
		return times, usec
	}
	panic("no CPU counter in this container")
}

// killMain: is the child dead in time, and does the next execution succeed?
func killMain(args []string) {
	fs := flag.NewFlagSet("kill", flag.ExitOnError)
	n := fs.Int("n", 50, "runs per script")
	pass := fs.Duration("pass", 10*time.Millisecond, "limit to dead")
	nice := fs.Int("nice", 0, "priority of the supervisor (fallback: -10)")
	must(fs.Parse(args))
	must(setNice(*nice))

	limit := turnLimitMs * time.Millisecond
	s := newSupervisor(limit, 2)
	for _, sc := range killScripts {
		var toSignal, signalToDead, toDead []time.Duration
		good, early, byTimer := 0, 0, 0
		for i := range *n {
			s.waitFull()
			_, before := throttled()
			a, k := s.execute(sc.src, nil)
			_, after := throttled()
			next, _ := s.execute(handlerJS+handlerCall(i), nil)
			over := k.Dead - limit
			ok := handlerOK(next, i)
			if k.Signal < limit {
				early++
			}
			if k.Timer {
				byTimer++
			}
			if k.Signal >= limit && over <= *pass && ok {
				good++
			}
			toSignal = append(toSignal, k.Signal-limit)
			signalToDead = append(signalToDead, k.Dead-k.Signal)
			toDead = append(toDead, over)
			emit(map[string]any{"case": "kill", "script": sc.name, "run": i, "limit_to_signal_ms": ms(k.Signal - limit),
				"signal_to_dead_ms": ms(k.Dead - k.Signal), "limit_to_dead_ms": ms(over), "by_timer": k.Timer, "throttled_ms": float64(after-before) / 1000, "answer": a, "next_ok": ok})
		}
		fmt.Printf("INFO %s limit to signal: %s\nINFO %s signal to dead: %s\n", sc.name, summary(toSignal), sc.name, summary(signalToDead))
		verdict(good == *n, "kill %s: %d of %d dead within %v and next execution right; limit to dead %s; killed by the timer %d, ended before the limit (invalid) %d",
			sc.name, good, *n, *pass, summary(toDead), byTimer, early)
	}
}

// memMain: peak memory of the whole container. It needs a container of its own,
// because the kernel only keeps the highest value since the start.
func memMain(args []string) {
	fs := flag.NewFlagSet("mem", flag.ExitOnError)
	n := fs.Int("n", 20, "runs")
	limitMs := fs.Int("limit", turnLimitMs, "ms before the kill")
	hold := fs.Bool("hold", false, "mem-hold instead of mem-loop: reach the cap and stay there")
	children := fs.Int("children", 2, "2 = with a spare, 1 = without")
	passMiB := fs.Float64("pass", 450, "peak in MiB")
	must(fs.Parse(args))
	name, src := "mem-loop", memLoop
	if *hold {
		name, src = "mem-hold", memHold
	}

	s := newSupervisor(time.Duration(*limitMs)*time.Millisecond, *children)
	oks, killed, atCap := 0, 0, 0
	var mostHeap, mostCache float64
	for i := range *n {
		s.waitFull()
		// Read just before the kill, while the child still has its memory.
		a, k := s.execute(src, func(answer) {
			heap, cache := memorySplitMiB()
			mostHeap, mostCache = max(mostHeap, heap), max(mostCache, cache)
		})
		next, _ := s.execute(handlerJS+handlerCall(i), nil)
		if handlerOK(next, i) {
			oks++
		}
		if k.Signal >= s.limit {
			killed++
		}
		// The engine stops the empty loop itself, so the child can still report.
		if a.Memory >= guestMemory>>20 {
			atCap++
		}
		emit(map[string]any{"case": "mem", "script": name, "run": i, "peak_mib": memoryPeakMiB(), "dead_ms": ms(k.Dead), "answer": a, "next_ok": handlerOK(next, i)})
	}
	s.waitFull()
	heap, cache := memorySplitMiB()
	fmt.Printf("INFO %s, highest just before a kill: heap %.0f MiB, file cache %.0f MiB; at the end: heap %.0f MiB, file cache %.0f MiB\n", name, mostHeap, mostCache, heap, cache)
	reached := ""
	if *hold {
		reached = fmt.Sprintf(", %d at the engine's cap", atCap)
	}
	peak, kills := memoryPeakMiB(), oomKills()
	verdict(peak < *passMiB && kills == 0 && oks == *n && killed == *n && (!*hold || atCap == *n),
		"%s %d runs, %d of them ran until the limit of %d ms%s, %d children: peak %.0f MiB (pass < %.0f), %d kernel kills, next execution right %d of %d",
		name, *n, killed, *limitMs, reached, *children, peak, *passMiB, kills, oks, *n)
}

// memorySplitMiB separates the processes' own memory from cached file pages,
// which the kernel can drop but which count toward the peak.
func memorySplitMiB() (heap, cache float64) {
	for _, src := range [][3]string{
		{"/sys/fs/cgroup/memory.stat", "anon", "file"},
		{"/sys/fs/cgroup/memory/memory.stat", "total_rss", "total_cache"},
	} {
		b, err := os.ReadFile(src[0])
		if err != nil {
			continue
		}
		for _, l := range strings.Split(string(b), "\n") {
			if f := strings.Fields(l); len(f) == 2 {
				v, _ := strconv.ParseFloat(f[1], 64)
				switch f[0] {
				case src[1]:
					heap = v / (1 << 20)
				case src[2]:
					cache = v / (1 << 20)
				}
			}
		}
		return heap, cache
	}
	panic("no memory.stat in this container")
}

func readNumber(path string) (float64, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0, false
	}
	v, err := strconv.ParseFloat(strings.TrimSpace(string(b)), 64)
	return v, err == nil
}

// memoryPeakMiB reads cgroup v2, or the same counter of cgroup v1.
func memoryPeakMiB() float64 {
	for _, path := range []string{"/sys/fs/cgroup/memory.peak", "/sys/fs/cgroup/memory/memory.max_usage_in_bytes"} {
		if v, ok := readNumber(path); ok {
			return v / (1 << 20)
		}
	}
	panic("no peak memory counter in this container")
}

func oomKills() int {
	for _, path := range []string{"/sys/fs/cgroup/memory.events", "/sys/fs/cgroup/memory/memory.oom_control"} {
		b, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		for _, l := range strings.Split(string(b), "\n") {
			if f := strings.Fields(l); len(f) == 2 && f[0] == "oom_kill" {
				n, err := strconv.Atoi(f[1])
				must(err)
				return n
			}
		}
	}
	panic("no OOM counter in this container")
}

// loadMain: executions back to back. run.sh starts two containers at once.
func loadMain(args []string) {
	fs := flag.NewFlagSet("load", flag.ExitOnError)
	d := fs.Duration("for", 5*time.Minute, "duration")
	name := fs.String("name", "1", "container name in the output")
	must(fs.Parse(args))

	s := newSupervisor(turnLimitMs*time.Millisecond, 2)
	n, wrong := 0, 0
	start := time.Now()
	for time.Since(start) < *d {
		if a, _ := s.execute(handlerJS+handlerCall(n), nil); !handlerOK(a, n) {
			wrong++
			emit(map[string]any{"case": "load", "container": *name, "run": n, "answer": a})
		}
		n++
	}
	took := time.Since(start)
	s.waitFull()
	var times []time.Duration
	for range n {
		times = append(times, <-s.replaced)
	}
	pauses, usec := throttled()
	fmt.Printf("INFO container %s was paused by its CPU limit %d times, %d ms in total\n", *name, pauses, usec/1000)
	verdict(pct(times, 95) <= 75*time.Millisecond && wrong == 0, "replace under load, container %s: killed to spare ready %s (pass p95 <= 75); %.1f executions/s, %d wrong, %d kernel kills",
		*name, summary(times), float64(n)/took.Seconds(), wrong, oomKills())
}

// appMain: the first turn of an app of one size, from sending the code.
func appMain(args []string) {
	fs := flag.NewFlagSet("app", flag.ExitOnError)
	n := fs.Int("n", 200, "runs")
	kib := fs.Int("kib", 256, "size of the app")
	must(fs.Parse(args))

	// A long limit, so that a slow first turn is measured and not cut off.
	s := newSupervisor(2*time.Second, 2)
	app := bigApp(*kib << 10)
	var turns []time.Duration
	wrong := 0
	for i := range *n {
		s.waitFull()
		var got time.Duration
		start := time.Now()
		a, _ := s.execute(app+handlerCall(i), func(answer) { got = time.Since(start) })
		if !handlerOK(a, i) {
			wrong++
		}
		turns = append(turns, got)
		emit(map[string]any{"case": "app", "kib": *kib, "run": i, "first_turn_ms": ms(got), "child_ms": a.Ms, "err": a.Err})
	}
	p95 := pct(turns, 95)
	verdict(p95 <= 50*time.Millisecond && wrong == 0, "first turn of a %d KiB app: %s (pass p95 <= 50; fallback 200: %v), %d wrong",
		len(app)>>10, summary(turns), p95 <= 200*time.Millisecond, wrong)
}

// leftMain: a hostile child, then a child that looks for what it left. With
// -control nothing is cleaned up, and the case passes only if that is noticed.
func leftMain(args []string) {
	fs := flag.NewFlagSet("left", flag.ExitOnError)
	n := fs.Int("n", 20, "runs")
	control := fs.Bool("control", false, "switch the clean-up off")
	must(fs.Parse(args))

	s := newSupervisor(10*time.Second, 2)
	s.noSweep = *control
	clean, spareOK, cacheWritten := 0, 0, 0
	for i := range *n {
		// Both ready children stay alive beside the hostile one, as a spare would.
		s.waitFull()
		live := make([]string, 0, s.size)
		for range s.size {
			c := s.next()
			live = append(live, fmt.Sprint(c.uid))
			s.ready <- c
		}
		hostile, err := s.start("hostile")
		must(err)
		did, _ := s.run(hostile, "", "", nil)
		if did.Err != "" {
			panic("the hostile child did not finish: " + did.Err)
		}
		if strings.Contains(did.Out, cacheWrite+": worked") {
			cacheWritten++
		}
		if i == 0 {
			fmt.Printf("the hostile child reports:\n%s\n", did.Out)
		}
		inspector, err := s.start("inspect")
		must(err)
		seen, _ := s.run(inspector, strings.Join(live, " "), "", nil)
		var l leftovers
		must(json.Unmarshal([]byte(seen.Out), &l))
		if l.count() == 0 {
			clean++
		}
		next, _ := s.execute(handlerJS+handlerCall(i), nil)
		if handlerOK(next, i) {
			spareOK++
		}
		emit(map[string]any{"case": "left", "run": i, "control": *control, "left": l, "next_ok": handlerOK(next, i)})
	}
	if *control {
		verdict(clean == 0, "leftovers control without clean-up: leftovers noticed in %d of %d runs", *n-clean, *n)
		return
	}
	verdict(clean == *n && spareOK == *n && cacheWritten == 0, "leftovers: nothing left in %d of %d runs, next execution right in %d, compile cache written in %d", clean, *n, spareOK, cacheWritten)
}

// raceMain is the test of the Security & Multi-Tenancy Reviewer (TICK-1749):
// does a sweep miss files that dying processes are still creating?
func raceMain(args []string) {
	fs := flag.NewFlagSet("race", flag.ExitOnError)
	n := fs.Int("n", 60, "sweeps per folder")
	must(fs.Parse(args))

	uid := uint32(firstUID)
	for _, dir := range floodDirs {
		dirty, failed := 0, 0
		var took []time.Duration
		for i := range *n {
			uid++
			for range 3 {
				_, err := syscall.ForkExec("/proc/self/exe", []string{"sp2", "hostile-flood", dir}, &syscall.ProcAttr{
					Dir: "/", Files: []uintptr{0, 1, 2},
					Sys: &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: uid, Gid: uid}},
				})
				must(err)
			}
			time.Sleep(30 * time.Millisecond)
			start := time.Now()
			err := sweep(uid)
			took = append(took, time.Since(start))
			time.Sleep(5 * time.Millisecond)
			var left []string // nothing else uses these folders
			for _, root := range writableRoots {
				entries, _ := os.ReadDir(root)
				for _, e := range entries {
					left = append(left, filepath.Join(root, e.Name()))
				}
			}
			if err != nil {
				failed++
			}
			if len(left) > 0 {
				dirty++
			}
			if err != nil || len(left) > 0 {
				emit(map[string]any{"case": "race", "dir": dir, "run": i, "err": fmt.Sprint(err), "left": left})
				must(sweep(uid)) // nothing is running any more, so this one is complete
			}
		}
		verdict(dirty == 0 && failed == 0, "sweep while three processes create files in %s: files left in %d of %d, sweep failed in %d, took %s", dir, dirty, *n, failed, summary(took))
	}
}
