package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// Lease kinds and places.
const (
	kindKC  = "kc"
	kindObs = "obs"
	// holderObs is the lease holder of the shared OpenObserve and Prometheus.
	holderObs = "obs"
)

// Lease is one placement: a task's Keycloak with its PostgreSQL, or the shared
// OpenObserve and Prometheus.
type Lease struct {
	Holder  string `json:"holder"`
	Kind    string `json:"kind"`
	Account int    `json:"account"` // 0 is local Docker
	Box     string `json:"box,omitempty"`
	Project string `json:"project"`
	// HTTPPort and MgmtPort are the localhost ports clients use (Keycloak 8080
	// and 9000; OpenObserve 5080 and Prometheus 9091 for obs).
	HTTPPort int `json:"http_port"`
	MgmtPort int `json:"mgmt_port"`
	// BoxHTTPPort and BoxMgmtPort are the loopback ports on the machine that
	// runs Docker; they equal the two above when that machine is this one.
	BoxHTTPPort int `json:"box_http_port"`
	BoxMgmtPort int `json:"box_mgmt_port"`
	// CorePort is the host port of the task's own nava-core (kc leases only).
	CorePort int `json:"core_port,omitempty"`
	// OperatorPort is the host port of the task's own nava-onboard, which
	// serves the operator web app (kc leases only).
	OperatorPort int `json:"operator_port,omitempty"`
	ForwardPID   int `json:"forward_pid,omitempty"`
	// ForwardStart identifies the forward process (its start time): a pid alone
	// can name some other process after a reboot.
	ForwardStart string    `json:"forward_start,omitempty"`
	restart      bool      // this run resumed the box: its port-forward must be started again
	Created      time.Time `json:"created"`
}

// Remote reports whether the lease runs on an InstaBox box.
func (l Lease) Remote() bool { return l.Account > 0 }

// BoxRec records a box this tool knows: Created is true only for a box this
// tool created, the only kind it ever stops.
type BoxRec struct {
	Name    string `json:"name"`
	Created bool   `json:"created"`
}

// State is the content of the lease file.
type State struct {
	Leases []Lease           `json:"leases"`
	Boxes  map[string]BoxRec `json:"boxes,omitempty"` // key: account number
}

func (s State) find(holder, kind string) (int, bool) {
	for i, l := range s.Leases {
		if l.Holder == holder && l.Kind == kind {
			return i, true
		}
	}
	return 0, false
}

func (s *State) remove(holder, kind string) {
	out := s.Leases[:0]
	for _, l := range s.Leases {
		if l.Holder != holder || l.Kind != kind {
			out = append(out, l)
		}
	}
	s.Leases = out
}

// onAccount counts the leases of a kind on an account.
func (s State) onAccount(account int, kind string) int {
	n := 0
	for _, l := range s.Leases {
		if l.Account == account && l.Kind == kind {
			n++
		}
	}
	return n
}

// Store keeps the State in a JSON file guarded by a lock file.
type Store struct {
	Path       string
	Now        func() time.Time
	Wait       time.Duration // how long Update waits for the lock
	StaleAfter time.Duration // a lock file older than this is a crashed holder's
	Poll       time.Duration
}

var errLockTimeout = errors.New("kcpool: timed out waiting for the lease lock")

func (s Store) lock(ctx context.Context) (func(), error) {
	if err := os.MkdirAll(filepath.Dir(s.Path), 0o700); err != nil {
		return nil, err
	}
	lp := s.Path + ".lock"
	deadline := s.Now().Add(s.Wait)
	for {
		f, err := os.OpenFile(lp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600) // #nosec G304 -- the developer's own state path
		if err == nil {
			_, _ = fmt.Fprintf(f, "%d\n", os.Getpid())
			_ = f.Close()
			return func() { _ = os.Remove(lp) }, nil
		}
		if !errors.Is(err, os.ErrExist) && !errors.Is(err, os.ErrPermission) { // Windows: the file is being deleted
			return nil, err
		}
		if fi, serr := os.Stat(lp); serr == nil && s.Now().Sub(fi.ModTime()) > s.StaleAfter {
			_ = os.Remove(lp) // the holder crashed
			continue
		}
		if !s.Now().Before(deadline) {
			return nil, errLockTimeout
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(s.Poll):
		}
	}
}

// Load reads the state; a missing file is the empty state.
func (s Store) Load() (State, error) {
	var st State
	b, err := os.ReadFile(s.Path)
	for i := 0; err != nil && !errors.Is(err, os.ErrNotExist) && i < 20; i++ {
		time.Sleep(10 * time.Millisecond) // Windows: a rename in flight
		b, err = os.ReadFile(s.Path)
	}
	if errors.Is(err, os.ErrNotExist) {
		return st, nil
	}
	if err != nil {
		return st, err
	}
	if err := json.Unmarshal(b, &st); err != nil {
		return State{}, fmt.Errorf("kcpool: %s is not valid JSON: %w", s.Path, err)
	}
	return st, nil
}

func (s Store) save(st State) error {
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(s.Path), "kc-leases-*.tmp")
	if err != nil {
		return err
	}
	_, werr := f.Write(b)
	if cerr := errors.Join(werr, f.Close()); cerr != nil {
		_ = os.Remove(f.Name())
		return cerr
	}
	// Windows refuses to replace a file a reader has open at that instant.
	for i := 0; ; i++ {
		if err = os.Rename(f.Name(), s.Path); err == nil || i == 20 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err != nil {
		_ = os.Remove(f.Name())
	}
	return err
}

// Update runs fn on the state while holding the lock and saves the result.
func (s Store) Update(ctx context.Context, fn func(*State) error) error {
	unlock, err := s.lock(ctx)
	if err != nil {
		return err
	}
	defer unlock()
	st, err := s.Load()
	if err != nil {
		return err
	}
	// fn leaves the state consistent even when it fails (a box it created is
	// recorded), so the state is saved either way.
	ferr := fn(&st)
	if serr := s.save(st); serr != nil {
		return errors.Join(ferr, serr)
	}
	return ferr
}
