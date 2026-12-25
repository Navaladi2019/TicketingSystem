package main

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
)

// Cloud is one InstaBox account's API, as far as this tool uses it. It never
// deletes a box.
type Cloud interface {
	Inspect(ctx context.Context, account int) (AcctInfo, error)
	Create(ctx context.Context, account int, name string) error
	Resume(ctx context.Context, account int, name string) error
	Stop(ctx context.Context, account int, name string) error
}

// Cmd is one command on a machine.
type Cmd struct {
	Args    []string
	Env     []string // K=V
	Timeout time.Duration
	Stream  io.Writer // local machine only: live output
}

// Machine is where Docker runs: a box or this computer.
type Machine interface {
	Run(ctx context.Context, c Cmd) (string, error)
	// Sync copies the repo paths the compose files need (a no-op locally).
	Sync(ctx context.Context, root string, paths []string) error
	// Dir is the directory the compose files are in.
	Dir() string
}

// Host hands out machines; account 0 is this computer.
type Host interface {
	Machine(account int, box string) Machine
}

// Forwarder runs port-forwards as detached processes.
type Forwarder interface {
	Start(ctx context.Context, account int, box string, pairs [][2]int, logName string) (pid int, start string, err error)
	// Alive and Stop act only on the process that has this pid and start time.
	Alive(pid int, start string) bool
	Stop(pid int, start string)
}

// NetOps looks at local ports.
type NetOps interface {
	Free(port int) bool
	Listening(port int) bool
}

// App is the allocator with its dependencies.
type App struct {
	Store    Store
	Set      Settings
	Accounts []int
	Cloud    Cloud
	Host     Host
	Fwd      Forwarder
	Net      NetOps
	Root     string
	Out      io.Writer
	Now      func() time.Time
	Sleep    func(context.Context, time.Duration) error
	// Grace is how long a new lease may have no containers before it counts as stale.
	Grace         time.Duration
	HealthWait    time.Duration
	BoxNamePrefix string
}

// Result is what up reports.
type Result struct {
	KC, Obs Lease
}

// Compose file sets.
const (
	baseFile    = "compose.yaml"
	kcFile      = "deploy/compose/dev-remote/kc.override.yaml"
	obsFile     = "deploy/compose/dev-remote/obs.override.yaml"
	remoteFile  = "compose.remote-infra.yaml"
	remoteDir   = "/data/home/nava-dev/src"
	obsProject  = "nava-obs"
	obsHTTPBase = 5080
	obsMgmtBase = 9091
)

// syncPaths are the repo paths a box needs: the compose file and everything
// compose.yaml reads for the services this tool starts.
func syncPaths() []string {
	return []string{
		baseFile, "db/pg_hba.conf", "deploy/compose/pgbouncer/pgbouncer.ini",
		"deploy/compose/keycloak", "deploy/compose/prometheus/rules", "deploy/compose/dev-remote",
	}
}

func (a *App) logf(format string, args ...any) { _, _ = fmt.Fprintf(a.Out, format+"\n", args...) }

func (a *App) boxName(account int) string {
	return a.BoxNamePrefix + strconv.Itoa(account)
}

// ensureBox makes the account's box exist and run, creating it only when the
// account has none (one machine per free account).
func (a *App) ensureBox(ctx context.Context, st *State, account int) (string, bool, error) {
	info, err := a.Cloud.Inspect(ctx, account)
	if err != nil {
		return "", false, err
	}
	if !info.Usable(a.Now()) {
		if info.Box != nil && info.Box.CooldownUntil.After(a.Now()) {
			return "", false, fmt.Errorf("account %d: box %s is in cooldown until %s", account, info.Box.Name, info.Box.CooldownUntil.Format(time.RFC3339))
		}
		return "", false, fmt.Errorf("account %d is not usable", account)
	}
	if st.Boxes == nil {
		st.Boxes = map[string]BoxRec{}
	}
	key := strconv.Itoa(account)
	if info.Box == nil {
		name := a.boxName(account)
		a.logf("account %d: creating box %s", account, name)
		if err := a.Cloud.Create(ctx, account, name); err != nil {
			return "", false, err
		}
		st.Boxes[key] = BoxRec{Name: name, Created: true}
		return name, false, nil
	}
	if _, ok := st.Boxes[key]; !ok || st.Boxes[key].Name != info.Box.Name {
		st.Boxes[key] = BoxRec{Name: info.Box.Name} // found, not created by us
	}
	if info.Box.State != stateRunning {
		a.logf("account %d: resuming box %s", account, info.Box.Name)
		if err := a.Cloud.Resume(ctx, account, info.Box.Name); err != nil {
			return "", false, err
		}
		return info.Box.Name, true, nil
	}
	return info.Box.Name, false, nil
}

// containersGone reports whether a lease's compose project has no containers.
// Any doubt (box not running, command failed) is "not gone".
func (a *App) containersGone(ctx context.Context, l Lease) bool {
	if l.Remote() {
		info, err := a.Cloud.Inspect(ctx, l.Account)
		if err != nil || info.Box == nil || info.Box.State != stateRunning {
			return false
		}
	}
	out, err := a.Host.Machine(l.Account, l.Box).Run(ctx, Cmd{Args: []string{"docker", "compose", "-p", l.Project, "ps", "-aq"}, Timeout: time.Minute})
	return err == nil && strings.TrimSpace(out) == ""
}

// reclaim drops stale leases: past the grace period with no containers left,
// or older than the TTL. A lease that is old but still has containers is torn
// down first, so nothing is left running on the box under no lease; when that
// fails the lease stays.
func (a *App) reclaim(ctx context.Context, st *State) {
	kept := st.Leases[:0]
	for _, l := range st.Leases {
		age := a.Now().Sub(l.Created)
		gone := age > a.Grace && a.containersGone(ctx, l)
		if !gone && age <= a.Set.LeaseTTL {
			kept = append(kept, l)
			continue
		}
		if !gone {
			if err := a.teardown(ctx, l, l.Kind == kindKC); err != nil {
				a.logf("cannot reclaim stale lease %s (%s), kept: %v", l.Holder, l.Project, err)
				kept = append(kept, l)
				continue
			}
		}
		a.logf("reclaimed stale lease %s (%s)", l.Holder, l.Project)
		a.Fwd.Stop(l.ForwardPID, l.ForwardStart)
	}
	st.Leases = kept
}

// leaseObs finds or places the shared OpenObserve and Prometheus lease.
func (a *App) leaseObs(ctx context.Context, st *State) (Lease, error) {
	inspect := a.inspector(ctx)
	if i, ok := st.find(holderObs, kindObs); ok {
		l := st.Leases[i]
		if !l.Remote() || inspect(l.Account).Usable(a.Now()) {
			return l, nil
		}
		a.logf("account %d is unavailable: OpenObserve and Prometheus move to local Docker", l.Account)
		a.Fwd.Stop(l.ForwardPID, l.ForwardStart)
		st.remove(holderObs, kindObs)
	}
	account := placeObs(a.Accounts, a.Now(), inspect)
	l := Lease{Holder: holderObs, Kind: kindObs, Account: account, Project: obsProject, Created: a.Now()}
	local, _ := st.usedPorts("")
	var err error
	if l.HTTPPort, err = pickPort(obsHTTPBase, local, a.Net.Free); err != nil {
		return Lease{}, err
	}
	local[l.HTTPPort] = true
	if l.MgmtPort, err = pickPort(obsMgmtBase, local, a.Net.Free); err != nil {
		return Lease{}, err
	}
	l.BoxHTTPPort, l.BoxMgmtPort = l.HTTPPort, l.MgmtPort
	if account > 0 {
		if l.Box, _, err = a.ensureBox(ctx, st, account); err != nil {
			return Lease{}, err
		}
		l.BoxHTTPPort, l.BoxMgmtPort = obsHTTPBase, obsMgmtBase
	}
	st.Leases = append(st.Leases, l)
	return l, nil
}

// operatorBase is compose.yaml's default NAVA_OPERATOR_PORT.
const operatorBase = 18082

// takenLocal is every local port a lease holds.
func (a *App) takenLocal(st *State) map[int]bool {
	local, _ := st.usedPorts("")
	for _, x := range st.Leases {
		local[x.CorePort], local[x.OperatorPort] = true, true
	}
	return local
}

// leaseKC finds or places a task's Keycloak lease.
func (a *App) leaseKC(ctx context.Context, st *State, task string) (Lease, error) {
	if i, ok := st.find(task, kindKC); ok {
		if st.Leases[i].OperatorPort == 0 { // a lease from before the port was leased
			var err error
			if st.Leases[i].OperatorPort, err = pickPort(operatorBase, a.takenLocal(st), a.Net.Free); err != nil {
				return Lease{}, err
			}
		}
		return st.Leases[i], nil
	}
	account := placeKC(st, a.Set, a.Accounts, a.Now(), a.inspector(ctx))
	l := Lease{Holder: task, Kind: kindKC, Account: account, Project: "kc-" + slug(task), Created: a.Now()}
	local := a.takenLocal(st)
	var err error
	if l.HTTPPort, err = pickPort(18081, local, a.Net.Free); err != nil {
		return Lease{}, err
	}
	local[l.HTTPPort] = true
	if l.MgmtPort, err = pickPort(19000, local, a.Net.Free); err != nil {
		return Lease{}, err
	}
	local[l.MgmtPort] = true
	if l.CorePort, err = pickPort(18080, local, a.Net.Free); err != nil {
		return Lease{}, err
	}
	local[l.CorePort] = true
	if l.OperatorPort, err = pickPort(operatorBase, local, a.Net.Free); err != nil {
		return Lease{}, err
	}
	l.BoxHTTPPort, l.BoxMgmtPort = l.HTTPPort, l.MgmtPort
	if account > 0 {
		if l.Box, _, err = a.ensureBox(ctx, st, account); err != nil {
			return Lease{}, err
		}
		_, onBox := st.usedPorts(l.Box)
		if l.BoxHTTPPort, err = pickPort(18081, onBox, func(int) bool { return true }); err != nil {
			return Lease{}, err
		}
		onBox[l.BoxHTTPPort] = true
		if l.BoxMgmtPort, err = pickPort(19000, onBox, func(int) bool { return true }); err != nil {
			return Lease{}, err
		}
	}
	st.Leases = append(st.Leases, l)
	return l, nil
}

// inspector returns a memoised, lazy per-account lookup; an account that
// cannot be reached counts as unusable.
func (a *App) inspector(ctx context.Context) func(int) AcctInfo {
	seen := map[int]AcctInfo{}
	return func(account int) AcctInfo {
		if v, ok := seen[account]; ok {
			return v
		}
		v, err := a.Cloud.Inspect(ctx, account)
		if err != nil {
			a.logf("account %d unreachable: %v", account, err)
			v = AcctInfo{}
		}
		seen[account] = v
		return v
	}
}

func composeArgs(project string, files ...string) []string {
	args := []string{"docker", "compose", "-p", project}
	for _, f := range files {
		args = append(args, "-f", f)
	}
	return args
}

func portEnv(kv ...any) []string {
	var out []string
	for i := 0; i+1 < len(kv); i += 2 {
		out = append(out, fmt.Sprintf("%v=%v", kv[i], kv[i+1]))
	}
	return out
}

// kcEnv is the environment the Keycloak project files need. The realm import
// puts the operator port in nava-operator-web's redirect addresses.
func kcEnv(l Lease) []string {
	return portEnv("KC_BOX_HTTP_PORT", l.BoxHTTPPort, "KC_BOX_MGMT_PORT", l.BoxMgmtPort,
		"NAVA_OPERATOR_PORT", l.OperatorPort,
		"KEYCLOAK_PUBLIC_URL", "http://localhost:"+strconv.Itoa(l.HTTPPort))
}

func obsEnv(l Lease) []string {
	return portEnv("OPENOBSERVE_PORT", l.BoxHTTPPort, "PROMETHEUS_PORT", l.BoxMgmtPort)
}

// bring starts a lease's containers and its forward, and waits until they are healthy.
func (a *App) bring(ctx context.Context, l *Lease) error {
	m := a.Host.Machine(l.Account, l.Box)
	if l.Remote() {
		if err := m.Sync(ctx, a.Root, syncPaths()); err != nil {
			return err
		}
		// A box has no NTP and drifts (2m45s ahead was seen): Keycloak would sign
		// tokens whose iat nava-core refuses (30 s of skew). Set the clock from
		// this computer's on every up.
		if out, err := m.Run(ctx, Cmd{Args: []string{"sudo", "-n", "date", "-u", "-s", "@" + strconv.FormatInt(a.Now().Unix(), 10)}, Timeout: time.Minute}); err != nil {
			return fmt.Errorf("setting the clock of box %s: %w: %s", l.Box, err, tail(out))
		}
	}
	var containers []string
	run := func(env []string, args ...string) error {
		files := map[string]string{kindKC: kcFile, kindObs: obsFile}
		c := Cmd{Args: append(composeArgs(l.Project, baseFile, files[l.Kind]), args...), Env: env, Timeout: 10 * time.Minute}
		if !l.Remote() {
			c.Stream = a.Out
		}
		out, err := m.Run(ctx, c)
		if err != nil {
			return fmt.Errorf("%s: docker compose %s: %w\n%s", l.Project, args[0], err, tail(out))
		}
		return nil
	}
	if l.Kind == kindKC {
		containers = []string{l.Project + "-keycloak-1"}
		if err := run(kcEnv(*l), "build", "keycloak"); err != nil {
			return err
		}
		if err := run(kcEnv(*l), "up", "-d", "--no-deps", "keycloak", "kc-postgres"); err != nil {
			return err
		}
	} else {
		containers = []string{l.Project + "-openobserve-1", l.Project + "-prometheus-1"}
		if err := run(obsEnv(*l), "--profile", "operator", "up", "-d", "--no-deps", "openobserve", "prometheus"); err != nil {
			return err
		}
	}
	if l.Remote() && (l.restart || !a.Fwd.Alive(l.ForwardPID, l.ForwardStart) || !a.Net.Listening(l.HTTPPort)) {
		a.Fwd.Stop(l.ForwardPID, l.ForwardStart)
		pid, start, err := a.Fwd.Start(ctx, l.Account, l.Box, [][2]int{{l.HTTPPort, l.BoxHTTPPort}, {l.MgmtPort, l.BoxMgmtPort}}, l.Project)
		if err != nil {
			return err
		}
		l.ForwardPID, l.ForwardStart = pid, start
	}
	return a.waitHealthy(ctx, m, containers)
}

func (a *App) waitHealthy(ctx context.Context, m Machine, containers []string) error {
	deadline := a.Now().Add(a.HealthWait)
	for _, c := range containers {
		for {
			out, err := m.Run(ctx, Cmd{Args: []string{"docker", "inspect", "-f", "{{.State.Health.Status}}", c}, Timeout: time.Minute})
			if err == nil && strings.TrimSpace(out) == "healthy" {
				break
			}
			if !a.Now().Before(deadline) {
				return fmt.Errorf("%s did not become healthy in %s (last: %s)", c, a.HealthWait, strings.TrimSpace(tail(out)))
			}
			if err := a.Sleep(ctx, 5*time.Second); err != nil {
				return err
			}
		}
	}
	return nil
}

func tail(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > 2000 {
		s = s[len(s)-2000:]
	}
	return s
}

// stackEnv is the environment the task's local nava stack needs.
func stackEnv(task string, kc, obs Lease) []string {
	return append(portEnv("KC_LOCAL_HTTP_PORT", kc.HTTPPort, "KC_LOCAL_MGMT_PORT", kc.MgmtPort,
		"OBS_OO_PORT", obs.HTTPPort, "OBS_PROM_PORT", obs.MgmtPort, "NAVA_TASK_ID", task,
		"NAVA_CORE_PORT", kc.CorePort), kcEnv(kc)...)
}

func stackProject(task string) string { return "nava-" + slug(task) }

// Up places and starts the task's Keycloak and the shared telemetry, then the
// task's local stack wired to them.
func (a *App) Up(ctx context.Context, task string) (Result, error) {
	if !validTask(task) {
		return Result{}, fmt.Errorf("kcpool: %q is not a valid task id", task)
	}
	var res Result
	var fresh [2]bool // obs, kc: created by this call
	err := a.Store.Update(ctx, func(st *State) error {
		a.reclaim(ctx, st)
		_, hadObs := st.find(holderObs, kindObs)
		_, hadKC := st.find(task, kindKC)
		var err error
		if res.Obs, err = a.leaseObs(ctx, st); err != nil {
			return err
		}
		fresh[0] = !hadObs
		if res.KC, err = a.leaseKC(ctx, st, task); err != nil {
			return err
		}
		fresh[1] = !hadKC
		// An existing lease's box may have paused since: wake it.
		woken := map[int]bool{}
		for _, l := range []*Lease{&res.Obs, &res.KC} {
			if l.Remote() {
				_, woke, err := a.ensureBox(ctx, st, l.Account)
				if err != nil {
					return err
				}
				woken[l.Account] = woken[l.Account] || woke
			}
		}
		for _, l := range []*Lease{&res.Obs, &res.KC} {
			l.restart = woken[l.Account] // the tunnel of a resumed box is dead
		}
		return nil
	})
	if err != nil {
		return res, err
	}
	for i, l := range []*Lease{&res.Obs, &res.KC} {
		a.logf("%s: placed on %s", l.Project, placeName(*l))
		if err := a.bring(ctx, l); err != nil {
			for j, f := range []*Lease{&res.Obs, &res.KC} {
				if fresh[j] && j >= i { // not yet started: nothing runs under it
					a.release(ctx, f.Holder, f.Kind)
				}
			}
			if fresh[i] {
				// compose up may have started containers before it failed (a health timeout)
				_ = a.teardown(ctx, *l, l.Kind == kindKC)
				a.release(ctx, l.Holder, l.Kind)
			}
			return res, err
		}
		if err := a.Store.Update(ctx, func(st *State) error {
			if i, ok := st.find(l.Holder, l.Kind); ok {
				st.Leases[i].ForwardPID, st.Leases[i].ForwardStart = l.ForwardPID, l.ForwardStart
			}
			return nil
		}); err != nil {
			return res, err
		}
	}
	local := a.Host.Machine(0, "")
	args := append(composeArgs(stackProject(task), baseFile, remoteFile), "up", "-d", "--build", "--wait")
	if _, err := local.Run(ctx, Cmd{Args: args, Env: stackEnv(task, res.KC, res.Obs), Timeout: 30 * time.Minute, Stream: a.Out}); err != nil {
		return res, fmt.Errorf("the local stack %s did not become healthy: %w", stackProject(task), err)
	}
	a.logf("task %s ready: issuer http://localhost:%d/realms/nava, nava-core http://localhost:%d, OpenObserve http://localhost:%d, Prometheus http://localhost:%d",
		task, res.KC.HTTPPort, res.KC.CorePort, res.Obs.HTTPPort, res.Obs.MgmtPort)
	return res, nil
}

func placeName(l Lease) string {
	if l.Remote() {
		return fmt.Sprintf("account %d (box %s)", l.Account, l.Box)
	}
	return "local Docker"
}

// release removes a lease record (after a failed up) and its forward.
func (a *App) release(ctx context.Context, holder, kind string) {
	_ = a.Store.Update(ctx, func(st *State) error {
		if i, ok := st.find(holder, kind); ok {
			a.Fwd.Stop(st.Leases[i].ForwardPID, st.Leases[i].ForwardStart)
			st.remove(holder, kind)
		}
		return nil
	})
}
