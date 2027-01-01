package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"sync/atomic"
	"syscall"
	"time"
)

const (
	killGrace = 5 * time.Millisecond
	firstUID  = 20000 // every child gets its own user, never used again
)

// supervisor runs one execution at a time, each in a new child. ready holds the
// children that wait for work: the next one to use and, normally, one spare.
type supervisor struct {
	limit   time.Duration
	noSweep bool // positive control for the leftovers case only
	uids    atomic.Uint32
	ready   chan *child
	size    int
	failed  chan error
	// replaced gets "child killed" to "spare ready" for every replacement.
	replaced chan time.Duration
}

type child struct {
	pid     int
	uid     uint32
	in      *os.File
	answers chan answer
}

// killTimes are the supervisor's own readings, all relative to the hand-over.
type killTimes struct {
	Signal time.Duration // kill signal sent
	Dead   time.Duration // child reaped
	Timer  bool          // the limit plus 5 ms passed without an answer
}

func newSupervisor(limit time.Duration, children int) *supervisor {
	s := &supervisor{
		limit: limit, size: children,
		ready:    make(chan *child, children),
		failed:   make(chan error, 1),
		replaced: make(chan time.Duration, 1<<20),
	}
	s.uids.Store(firstUID)
	for range children {
		s.add("child")
	}
	return s
}

// add starts one child and waits until it can take work.
func (s *supervisor) add(mode string) {
	c, err := s.start(mode)
	if err != nil {
		select {
		case s.failed <- err:
		default:
		}
		return
	}
	s.ready <- c
}

func (s *supervisor) start(mode string) (*child, error) {
	childIn, in, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	out, childOut, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	null, err := os.OpenFile("/dev/null", os.O_RDWR, 0)
	if err != nil {
		return nil, err
	}
	defer null.Close()
	uid := s.uids.Add(1)
	pid, err := syscall.ForkExec("/proc/self/exe",
		[]string{"sp2", mode, strconv.Itoa(int(s.limit.Milliseconds()))},
		&syscall.ProcAttr{
			Dir:   "/",
			Env:   []string{"GOMEMLIMIT=192MiB", "QJS_CACHE_DIR=" + os.Getenv("QJS_CACHE_DIR")},
			Files: []uintptr{null.Fd(), null.Fd(), 2, childIn.Fd(), childOut.Fd()},
			Sys:   &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: uid, Gid: uid}},
		})
	childIn.Close()
	childOut.Close()
	if err != nil {
		return nil, fmt.Errorf("start child: %w", err)
	}
	c := &child{pid: pid, uid: uid, in: in, answers: make(chan answer, 1)}
	go c.read(out)
	select {
	case a, ok := <-c.answers:
		if ok && a.Ready {
			return c, nil
		}
		return nil, errors.New("child exited before it was ready")
	case <-time.After(30 * time.Second):
		return nil, errors.New("child not ready after 30 s")
	}
}

func (c *child) read(out *os.File) {
	defer out.Close()
	defer close(c.answers)
	sc := bufio.NewScanner(out)
	sc.Buffer(nil, 1<<20) // RFC-052 D19: at most 1 MiB from a child
	for sc.Scan() {
		var a answer
		if json.Unmarshal(sc.Bytes(), &a) != nil {
			return
		}
		c.answers <- a
	}
}

// next waits for a child that can take work.
func (s *supervisor) next() *child {
	select {
	case c := <-s.ready:
		return c
	case err := <-s.failed:
		panic(err)
	}
}

// waitFull waits until the next child and its spare are both ready.
func (s *supervisor) waitFull() {
	for len(s.ready) < s.size {
		select {
		case err := <-s.failed:
			panic(err)
		case <-time.After(200 * time.Microsecond):
		}
	}
}

// execute runs code in the next child, kills it, ends everything it left behind
// and starts its replacement ("" for none). answered, if set, is called before the kill.
func (s *supervisor) execute(code string, answered func(answer)) (answer, killTimes) {
	return s.run(s.next(), code, "child", answered)
}

func (s *supervisor) run(c *child, code, replacement string, answered func(answer)) (answer, killTimes) {
	line, err := json.Marshal(turn{Code: code})
	must(err)
	line = append(line, '\n')

	var a answer
	var k killTimes
	timer := time.NewTimer(s.limit + killGrace)
	defer timer.Stop()
	handedOver := time.Now() // before the write: the child cannot influence it
	written := make(chan struct{})
	go func() { // a child that never reads must not stop the supervisor
		_, _ = c.in.Write(line)
		close(written)
	}()
	select {
	case got, ok := <-c.answers:
		a = got
		if !ok {
			a.Err = "child died"
		}
	case <-timer.C:
		k.Timer = true
		a.Err = "killed at the limit"
	}
	if answered != nil {
		answered(a)
	}
	killed := time.Now()
	_ = syscall.Kill(c.pid, syscall.SIGKILL)
	k.Signal = killed.Sub(handedOver)
	for {
		_, err = syscall.Wait4(c.pid, nil, 0, nil)
		if !errors.Is(err, syscall.EINTR) {
			break
		}
	}
	k.Dead = time.Since(handedOver)
	must(err)
	c.in.Close() // also ends a write that nobody reads
	<-written
	go func() {
		for range c.answers { // a hostile child may have sent more
		}
	}()
	if !s.noSweep {
		must(sweep(c.uid))
	}
	if replacement == "" {
		return a, k
	}
	go func() {
		s.add(replacement)
		s.replaced <- time.Since(killed)
	}()
	return a, k
}
