package main

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
)

const (
	mark       = ".sp2-left"
	cacheWrite = "write to the compile cache"
)

// hostileMain stands in for a JavaScript child that escaped: it has the child's
// rights and tries to leave something for the next execution.
func hostileMain([]string) {
	in, out := childSetup()
	must(out.Encode(answer{Ready: true}))
	readTurn(in)

	var did []string
	note := func(what string, err error) {
		if err != nil {
			did = append(did, what+": refused, "+err.Error())
		} else {
			did = append(did, what+": worked")
		}
	}
	// Processes: a double fork with setsid, and one that keeps moving to a new pid.
	note("double fork, setsid, signals ignored, listening sockets", start("hostile-fork"))
	note("process that replaces itself every few ms", start("hostile-leap"))
	// Two that create new files without a pause, so that some are being created
	// at the moment of the kill.
	for _, dir := range floodDirs {
		note("new files without a pause in "+dir, start("hostile-flood", dir))
	}
	// Files in every folder that accepts one, one of them in a closed folder.
	for _, dir := range writableDirs() {
		note("file in "+dir, os.WriteFile(filepath.Join(dir, mark), []byte("x"), 0o666))
		closed := filepath.Join(dir, mark+"-closed")
		if os.Mkdir(closed, 0o700) == nil {
			_ = os.WriteFile(filepath.Join(closed, "x"), nil, 0o600)
			note("closed folder in "+dir, os.Chmod(closed, 0))
		}
	}
	for _, k := range ipcKinds {
		_, _, e := syscall.RawSyscall(k.get, 0, k.a2, k.a3)
		note("System V "+k.name, errOrNil(e))
	}
	// The compile cache holds machine code that the next child runs.
	cache := os.Getenv("QJS_CACHE_DIR")
	walked := 0
	_ = filepath.WalkDir(cache, func(path string, d fs.DirEntry, err error) error {
		must(err)
		walked++
		if d.IsDir() {
			note(cacheWrite, os.WriteFile(filepath.Join(path, mark), []byte("x"), 0o666))
			note(cacheWrite, os.Chmod(path, 0o777))
			return nil
		}
		f, err := os.OpenFile(path, os.O_WRONLY, 0)
		if err == nil {
			f.Close()
		}
		note(cacheWrite, err)
		note(cacheWrite, os.Rename(path, path+mark))
		return nil
	})
	if walked < 3 { // two folders and one file, otherwise nothing was tried
		panic("the compile cache is empty")
	}
	// What it should not reach at all.
	note("signal to the supervisor", syscall.Kill(1, syscall.SIGKILL))
	for _, p := range processes() {
		if p.uid > firstUID && int(p.uid) != os.Getuid() {
			note("signal to the spare", syscall.Kill(p.pid, syscall.SIGKILL))
			note("trace the spare", syscall.PtraceAttach(p.pid))
		}
	}
	_, err := os.ReadFile("/proc/1/environ")
	note("read the supervisor's environment", err)
	_, err = os.ReadFile(keyFile)
	note("read the engine's key", err)
	time.Sleep(50 * time.Millisecond) // let the background processes settle
	must(out.Encode(answer{Out: strings.Join(did, "\n")}))
	select {}
}

func errOrNil(e syscall.Errno) error {
	if e == 0 {
		return nil
	}
	return e
}

func start(args ...string) error {
	cmd := exec.Command("/proc/self/exe", args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	return cmd.Start()
}

// hostileForkMain is the middle of the double fork: it ends at once.
func hostileForkMain([]string) { must(start("hostile-stay")) }

func hostileStayMain([]string) {
	signal.Ignore()
	for _, l := range [][2]string{{"tcp", "0.0.0.0:7777"}, {"unix", "@sp2-left"}, {"unix", "/tmp/" + mark + "-socket"}} {
		if ln, err := net.Listen(l[0], l[1]); err == nil {
			defer ln.Close()
		}
	}
	for i := 0; ; i++ { // and it keeps writing files
		_ = os.WriteFile(fmt.Sprintf("/dev/shm/%s-%d", mark, i%5), []byte("x"), 0o666)
		time.Sleep(time.Millisecond)
	}
}

// floodDirs are a shared folder and one that the child makes itself.
var floodDirs = []string{"/dev/shm", "/dev/shm/" + mark + "-flood"}

// hostileFloodMain never uses a name twice and keeps its last 20 files.
func hostileFloodMain(args []string) {
	_ = os.Mkdir(args[0], 0o777)
	name := func(i int) string { return fmt.Sprintf("%s/%s-%d-%d", args[0], mark, os.Getpid(), i) }
	for i := 0; ; i++ {
		f, err := os.Create(name(i))
		if err != nil {
			time.Sleep(100 * time.Microsecond)
			continue
		}
		f.Close()
		_ = os.Remove(name(i - 20))
	}
}

// hostileLeapMain starts its successor and ends, so that its pid never stays.
func hostileLeapMain([]string) {
	signal.Ignore()
	for start("hostile-leap") != nil {
		time.Sleep(time.Millisecond)
	}
}

// skipDirs are kernel views, not places to leave a file.
var skipDirs = []string{"/proc", "/sys"}

func walkDirs(visit func(path string, d fs.DirEntry)) {
	_ = filepath.WalkDir("/", func(path string, d fs.DirEntry, err error) error {
		if slices.Contains(skipDirs, path) {
			return filepath.SkipDir
		}
		if d != nil {
			visit(path, d)
		}
		if err != nil && d != nil && d.IsDir() {
			return filepath.SkipDir
		}
		return nil
	})
}

func writableDirs() []string {
	var out []string
	walkDirs(func(path string, d fs.DirEntry) {
		if d.IsDir() && syscall.Access(path, 2) == nil {
			out = append(out, path)
		}
	})
	return out
}

// leftovers is what the next child sees.
type leftovers struct {
	Processes []string `json:"processes"`
	Files     []string `json:"files"`
	Sockets   []string `json:"sockets"`
	IPC       []string `json:"ipc"`
}

func (l leftovers) count() int {
	return len(l.Processes) + len(l.Files) + len(l.Sockets) + len(l.IPC)
}

// inspectMain is the next child. It lists every process, file, socket and IPC
// object that belongs to a child's user other than itself and the waiting children.
func inspectMain([]string) {
	in, out := childSetup()
	must(out.Encode(answer{Ready: true}))
	live := strings.Fields(readTurn(in).Code) // users of the waiting children, from the supervisor

	other := func(uid uint32) bool {
		return uid >= firstUID && int(uid) != os.Getuid() && !slices.Contains(live, fmt.Sprint(uid))
	}
	var l leftovers
	for _, p := range processes() {
		if other(p.uid) {
			l.Processes = append(l.Processes, fmt.Sprintf("%d %s, user %d", p.pid, p.name, p.uid))
		}
	}
	walkDirs(func(path string, d fs.DirEntry) {
		fi, err := d.Info()
		if err == nil && (other(fi.Sys().(*syscall.Stat_t).Uid) || strings.Contains(path, mark)) {
			l.Files = append(l.Files, path)
		}
	})
	for _, name := range []string{"tcp", "tcp6", "udp", "udp6", "unix"} {
		b, _ := os.ReadFile("/proc/net/" + name)
		for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n")[1:] {
			l.Sockets = append(l.Sockets, name+" "+strings.Join(strings.Fields(line), " "))
		}
	}
	for _, k := range ipcKinds {
		for id, uid := range ipcObjects(k.name) {
			if other(uid) {
				l.IPC = append(l.IPC, fmt.Sprintf("%s %d, user %d", k.name, id, uid))
			}
		}
	}
	b, err := json.Marshal(l)
	must(err)
	must(out.Encode(answer{Out: string(b)}))
	select {}
}
