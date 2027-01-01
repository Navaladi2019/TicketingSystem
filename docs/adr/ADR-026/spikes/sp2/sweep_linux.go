package main

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// writableRoots are the places where a child can create files in a read-only
// container. The leftovers case searches the whole file system for others.
var writableRoots = []string{"/tmp", "/dev/shm", "/dev/mqueue"}

const sweeperUID = 9999

// sweep ends every process of uid and removes its files and System V IPC
// objects. It works because no two children ever have the same user.
//
// The order matters: a process that is being killed can still finish creating a
// file, so nothing is removed before the last process is gone.
func sweep(uid uint32) error {
	if err := asUser(uid, killAll); err != nil {
		return err
	}
	if err := waitGone(uid); err != nil {
		return err
	}
	return asUser(uid, func() error {
		removeIPC(uid)
		return removeFiles(uid)
	})
}

// asUser runs f on a thread that has the child's user as effective user, so it
// can signal that user's processes and nobody else's, and they cannot signal
// it. Credentials belong to a thread in Linux. The thread is never unlocked, so
// Go throws it away afterwards.
func asUser(uid uint32, f func() error) error {
	done := make(chan error)
	go func() {
		runtime.LockOSThread()
		if _, _, e := syscall.RawSyscall(syscall.SYS_SETRESUID, sweeperUID, uintptr(uid), sweeperUID); e != 0 {
			done <- fmt.Errorf("setresuid: %w", e)
			return
		}
		done <- f()
	}()
	return <-done
}

// killAll reaches every process at once, so forking faster does not help.
func killAll() error {
	if _, _, e := syscall.RawSyscall(syscall.SYS_KILL, ^uintptr(0), uintptr(syscall.SIGKILL), 0); e != 0 && e != syscall.ESRCH {
		return fmt.Errorf("kill all: %w", e)
	}
	return nil
}

func waitGone(uid uint32) error {
	for deadline := time.Now().Add(2 * time.Second); ; time.Sleep(100 * time.Microsecond) {
		left := 0
		for _, p := range processes() {
			if p.uid == uid {
				left++
				_, _ = syscall.Wait4(p.pid, nil, syscall.WNOHANG, nil) // orphans become ours: we are process 1
			}
		}
		if left == 0 {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("%d processes of user %d survived the sweep", left, uid)
		}
	}
}

func removeFiles(uid uint32) error {
	for _, root := range writableRoots {
		entries, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		for _, e := range entries {
			path := filepath.Join(root, e.Name())
			if fi, err := os.Lstat(path); err != nil || fi.Sys().(*syscall.Stat_t).Uid != uid {
				continue
			}
			// The owner can make a closed folder readable again.
			_ = filepath.WalkDir(path, func(p string, d fs.DirEntry, _ error) error {
				if d != nil && d.IsDir() {
					_ = os.Chmod(p, 0o700)
				}
				return nil
			})
			if err := os.RemoveAll(path); err != nil {
				return err
			}
		}
	}
	return nil
}

// ipcKinds are the System V objects, which outlive the process that made them.
var ipcKinds = []struct {
	name     string
	get, ctl uintptr
	a2, a3   uintptr // arguments that create a private object
}{
	{name: "shm", get: syscall.SYS_SHMGET, ctl: syscall.SYS_SHMCTL, a2: 4096, a3: 0o600 | 0o1000},
	{name: "msg", get: syscall.SYS_MSGGET, ctl: syscall.SYS_MSGCTL, a2: 0o600 | 0o1000},
	{name: "sem", get: syscall.SYS_SEMGET, ctl: syscall.SYS_SEMCTL, a2: 1, a3: 0o600 | 0o1000},
}

// ipcObjects returns the ids of one kind with their owners.
func ipcObjects(kind string) map[uintptr]uint32 {
	b, err := os.ReadFile("/proc/sysvipc/" + kind)
	if err != nil {
		return nil
	}
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	uidCol := -1
	for i, h := range strings.Fields(lines[0]) {
		if h == "uid" {
			uidCol = i
		}
	}
	out := map[uintptr]uint32{}
	for _, l := range lines[1:] {
		f := strings.Fields(l)
		id, _ := strconv.Atoi(f[1])
		uid, _ := strconv.Atoi(f[uidCol])
		out[uintptr(id)] = uint32(uid)
	}
	return out
}

func removeIPC(uid uint32) {
	for _, k := range ipcKinds {
		for id, owner := range ipcObjects(k.name) {
			if owner != uid {
				continue
			}
			_, _, _ = syscall.RawSyscall(k.ctl, id, 0, 0) // IPC_RMID is 0
		}
	}
}

type process struct {
	pid  int
	uid  uint32
	name string
}

func processes() []process {
	entries, err := os.ReadDir("/proc")
	must(err)
	var out []process
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		b, err := os.ReadFile("/proc/" + e.Name() + "/status")
		if err != nil {
			continue // it ended in the meantime
		}
		p := process{pid: pid}
		for _, l := range strings.Split(string(b), "\n") {
			f := strings.Fields(l)
			if len(f) > 1 && f[0] == "Uid:" {
				uid, _ := strconv.Atoi(f[1])
				p.uid = uint32(uid)
			}
			if len(f) > 1 && f[0] == "Name:" {
				p.name = f[1]
			}
		}
		out = append(out, p)
	}
	return out
}

// setNice changes the priority of every thread of this process. Threads and
// children that start later inherit it.
func setNice(n int) error {
	tasks, err := os.ReadDir("/proc/self/task")
	if err != nil {
		return err
	}
	for _, t := range tasks {
		tid, _ := strconv.Atoi(t.Name())
		if err := syscall.Setpriority(syscall.PRIO_PROCESS, tid, n); err != nil {
			return fmt.Errorf("setpriority: %w", err)
		}
	}
	return nil
}
