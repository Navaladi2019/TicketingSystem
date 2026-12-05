package main

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Settings are the allocator's knobs.
type Settings struct {
	KCCap     int // Keycloak+PostgreSQL pairs per box (8 GiB)
	KCCapMain int // the same on account 1, which also holds OpenObserve and Prometheus
	LeaseTTL  time.Duration
}

// Cap returns how many Keycloaks an account takes.
func (s Settings) Cap(account int) int {
	if account == 1 {
		return min(s.KCCapMain, s.KCCap)
	}
	return s.KCCap
}

// Box states as InstaBox reports them.
const (
	stateRunning   = "running"
	stateSuspended = "suspended"
	stateStopped   = "stopped"
)

// BoxInfo is the part of a box this tool looks at.
type BoxInfo struct {
	Name          string
	State         string
	CooldownUntil time.Time
}

// AcctInfo is what one account looks like right now.
type AcctInfo struct {
	Reachable bool
	Box       *BoxInfo // nil: the account has no box yet
}

// Usable reports whether a Keycloak (or the telemetry) can go on the account:
// it has no box (one is created), or its box runs or can resume, outside a
// cooldown after the max-run cap.
func (a AcctInfo) Usable(now time.Time) bool {
	if !a.Reachable {
		return false
	}
	if a.Box == nil {
		return true
	}
	if a.Box.CooldownUntil.After(now) {
		return false
	}
	switch a.Box.State {
	case stateRunning, stateSuspended, stateStopped:
		return true
	}
	return false
}

// placeKC returns the account for a new Keycloak: the first with a free slot,
// or 0 (local Docker). inspect is called lazily, so an account that is not
// needed is never contacted.
func placeKC(st *State, set Settings, accounts []int, now time.Time, inspect func(int) AcctInfo) int {
	for _, a := range accounts {
		if st.onAccount(a, kindKC) >= set.Cap(a) {
			continue
		}
		if inspect(a).Usable(now) {
			return a
		}
	}
	return 0
}

// placeObs returns where the shared OpenObserve and Prometheus go: account 1
// when it is usable, else local Docker. They never go to accounts 2 or 3.
func placeObs(accounts []int, now time.Time, inspect func(int) AcctInfo) int {
	if len(accounts) > 0 && accounts[0] == 1 && inspect(1).Usable(now) {
		return 1
	}
	return 0
}

// pickPort returns the first port from base up that is not taken and that free
// reports as free.
func pickPort(base int, taken map[int]bool, free func(int) bool) (int, error) {
	for p := base; p < base+2000 && p < 65536; p++ {
		if !taken[p] && free(p) {
			return p, nil
		}
	}
	return 0, fmt.Errorf("kcpool: no free port from %d", base)
}

// usedPorts is every local and box port the leases hold.
func (s *State) usedPorts(box string) (local, onBox map[int]bool) {
	local, onBox = map[int]bool{}, map[int]bool{}
	for _, l := range s.Leases {
		local[l.HTTPPort], local[l.MgmtPort] = true, true
		if l.Box == box {
			onBox[l.BoxHTTPPort], onBox[l.BoxMgmtPort] = true, true
		}
	}
	return local, onBox
}

var taskRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,39}$`)

// validTask reports whether id can be a task id (it names containers).
func validTask(id string) bool { return taskRe.MatchString(id) && id != holderObs }

// slug turns a task id into a compose project suffix.
func slug(id string) string {
	return strings.NewReplacer(".", "-", "_", "-").Replace(strings.ToLower(id))
}

// accountKeys returns the account numbers that have a key set: 1 for
// INSTABOX_API_KEY, n for INSTABOX_API_KEY_n, in order. Never a count of its own.
func accountKeys(environ []string) []int {
	var out []int
	for _, kv := range environ {
		k, v, ok := strings.Cut(kv, "=")
		if !ok || v == "" {
			continue
		}
		switch {
		case k == "INSTABOX_API_KEY":
			out = append(out, 1)
		case strings.HasPrefix(k, "INSTABOX_API_KEY_"):
			if n, err := strconv.Atoi(strings.TrimPrefix(k, "INSTABOX_API_KEY_")); err == nil && n > 1 {
				out = append(out, n)
			}
		}
	}
	sort.Ints(out)
	return out
}

// keyEnv names the variable that holds an account's key.
func keyEnv(account int) string {
	if account == 1 {
		return "INSTABOX_API_KEY"
	}
	return "INSTABOX_API_KEY_" + strconv.Itoa(account)
}
