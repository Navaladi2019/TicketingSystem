package compose

import (
	"bufio"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// The connection budget (docs/budgets.md "Connection sizing", ADR-005 A5,
// AR-TICK-653-04): every server connection the compose stack can open to its
// one PostgreSQL, counted at its configured ceiling, must fit in
// max_connections minus superuser_reserved_connections.
//
// Through PgBouncer the ceiling is one server pool per (database entry, role)
// pair the stack logs in with, sized as PgBouncer sizes it: the role's
// [users] pool_size, else the entry's pool_size, else default_pool_size. The
// auth_user's lookup pool is counted once per entry. Direct logins are
// Keycloak's pool, Temporal's SQL pools (one per store per service, all
// services in one process) and the two one-shot schema jobs.

const (
	budgetCompose   = "../../compose.yaml"
	budgetComposeCI = "compose.ci.yaml"
	pgbouncerINI    = "pgbouncer/pgbouncer.ini"
	temporalConfig  = "temporal/config/compose.yaml"
	allocatorGo     = "../../cmd/nava-core/allocator.go"
	countPoolGo     = "../../cmd/nava-core/countpool.go"
	workerMainGo    = "../../cmd/nava-worker/main.go"
	// PostgreSQL's default superuser_reserved_connections; db-roles, the
	// only superuser login, uses it.
	defaultSuperuserReserved = 3
)

type pgbouncerConfig struct {
	DefaultPoolSize int
	AuthUser        string
	// DBPoolSize is each [databases] entry's pool_size, -1 when unset.
	DBPoolSize map[string]int
	// DBMaxConns is each [databases] entry's max_db_connections, the cap on
	// all its server connections whatever the role (TICK-1208: nava_slots).
	DBMaxConns map[string]int
	// DBPoolMode is each [databases] entry's pool_mode, "" when unset.
	DBPoolMode map[string]string
	// PoolMode is [pgbouncer] pool_mode.
	PoolMode string
	// UserPoolSize is each [users] entry's pool_size.
	UserPoolSize map[string]int
}

var iniKV = regexp.MustCompile(`(\w+)\s*=\s*(\S+)`)

func parsePgBouncerINI(t *testing.T, file string) pgbouncerConfig {
	t.Helper()
	f, err := os.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	c := pgbouncerConfig{DefaultPoolSize: 20, DBPoolSize: map[string]int{}, UserPoolSize: map[string]int{},
		DBMaxConns: map[string]int{}, DBPoolMode: map[string]string{}}
	section := ""
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, ";") || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "[") {
			section = strings.Trim(line, "[]")
			continue
		}
		name, val, ok := strings.Cut(line, "=")
		if !ok {
			t.Fatalf("%s: %q is not name = value", file, line)
		}
		name, val = strings.TrimSpace(name), strings.TrimSpace(val)
		setting := func(key string) int {
			for _, m := range iniKV.FindAllStringSubmatch(val, -1) {
				if m[1] == key {
					n, err := strconv.Atoi(m[2])
					if err != nil {
						t.Fatalf("%s: %s %s %q", file, name, key, m[2])
					}
					return n
				}
			}
			return -1
		}
		poolSize := func() int { return setting("pool_size") }
		switch section {
		case "databases":
			c.DBPoolSize[name] = poolSize()
			if n := setting("max_db_connections"); n >= 0 {
				c.DBMaxConns[name] = n
			}
			for _, m := range iniKV.FindAllStringSubmatch(val, -1) {
				if m[1] == "pool_mode" {
					c.DBPoolMode[name] = m[2]
				}
			}
		case "users":
			if n := poolSize(); n >= 0 {
				c.UserPoolSize[name] = n
			}
		case "pgbouncer":
			switch name {
			case "default_pool_size":
				n, err := strconv.Atoi(val)
				if err != nil {
					t.Fatalf("%s: default_pool_size %q", file, val)
				}
				c.DefaultPoolSize = n
			case "auth_user":
				c.AuthUser = val
			case "pool_mode":
				c.PoolMode = val
			case "reserve_pool_size":
				// A reserve pool adds server connections on top of every
				// pool; the budget below does not count them.
				if val != "0" {
					t.Fatalf("%s: reserve_pool_size = %s, which this budget does not count", file, val)
				}
			}
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	return c
}

// serverPool is the server pool size PgBouncer gives role on entry db.
func (c pgbouncerConfig) serverPool(db, role string) int {
	if n, ok := c.UserPoolSize[role]; ok {
		return n
	}
	if n := c.DBPoolSize[db]; n >= 0 {
		return n
	}
	return c.DefaultPoolSize
}

type composeService struct {
	Command     []string       `yaml:"command"`
	Environment map[string]any `yaml:"environment"`
	Deploy      struct {
		Replicas *int `yaml:"replicas"`
	} `yaml:"deploy"`
}

func loadComposeServices(t *testing.T, file string) map[string]composeService {
	t.Helper()
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Services map[string]composeService `yaml:"services"`
	}
	if err := yaml.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	return doc.Services
}

var envDefault = regexp.MustCompile(`\$\{[A-Za-z_]+:-([^}]*)\}`)

func envString(v any) string { return envDefault.ReplaceAllString(fmt.Sprint(v), "$1") }

// postgresSetting reads `-c name=value` from the postgres command, or def.
func postgresSetting(t *testing.T, cmd []string, name string, def int) int {
	t.Helper()
	for i, a := range cmd {
		if a != "-c" || i+1 >= len(cmd) {
			continue
		}
		k, v, _ := strings.Cut(cmd[i+1], "=")
		if k == name {
			n, err := strconv.Atoi(v)
			if err != nil {
				t.Fatalf("postgres -c %s=%q", name, v)
			}
			return n
		}
	}
	return def
}

func replicas(s composeService) int {
	if s.Deploy.Replicas != nil {
		return *s.Deploy.Replicas
	}
	return 1
}

// temporalCeiling is maxConns summed over the datastores, times the services
// one Temporal process runs (each opens its own pool per store).
func temporalCeiling(t *testing.T) (perService, services int) {
	t.Helper()
	b, err := os.ReadFile(temporalConfig)
	if err != nil {
		t.Fatal(err)
	}
	inServices := false
	for line := range strings.SplitSeq(string(b), "\n") {
		if m := regexp.MustCompile(`^\s+maxConns:\s*(\d+)`).FindStringSubmatch(line); m != nil {
			n, _ := strconv.Atoi(m[1])
			perService += n
		}
		switch {
		case line == "services:":
			inServices = true
		case inServices && regexp.MustCompile(`^\S`).MatchString(line):
			inServices = false
		case inServices && regexp.MustCompile(`^  [a-zA-Z]+:\s*$`).MatchString(line):
			services++
		}
	}
	if perService == 0 || services == 0 {
		t.Fatalf("%s: found maxConns %d over %d services", temporalConfig, perService, services)
	}
	return perService, services
}

func allocatorMaxConns(t *testing.T) int { return goConst(t, allocatorGo, "allocatorMaxConns") }

// goConst reads a top-level `const name = N` from file.
func goConst(t *testing.T, file, name string) int {
	t.Helper()
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?m)^const ` + name + ` = (\d+)$`).FindSubmatch(b)
	if m == nil {
		t.Fatalf("%s: no `const %s = N`", file, name)
	}
	n, _ := strconv.Atoi(string(m[1]))
	return n
}

// workerConst reads `name = N` from the const block of cmd/nava-worker/main.go.
func workerConst(t *testing.T, name string) int {
	t.Helper()
	b, err := os.ReadFile(workerMainGo)
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?m)^\s+` + name + `\s*= (\d+)$`).FindSubmatch(b)
	if m == nil {
		t.Fatalf("%s: no `%s = N` constant", workerMainGo, name)
	}
	n, _ := strconv.Atoi(string(m[1]))
	return n
}

// healthProbeConns is the worker's readiness probe (health.Postgres): one
// connection of its own on the same role.
const healthProbeConns = 1

// TestWorkerPoolsFitPgBouncer (TICK-712 review): through PgBouncer the
// worker's pools share nava_worker's server pool. The main pool, the record
// pipeline's own pool and the readiness probe must all fit in it, or a burst
// of writes holds every server connection in an open transaction while their
// audit transactions wait for one. The schema backfill's slot connections
// are not counted here: they go through nava_slots, a server pool of their
// own capped by max_db_connections (TestSlotEntryIsSessionPooled, TICK-1208).
func TestWorkerPoolsFitPgBouncer(t *testing.T) {
	t.Parallel()
	pgb := parsePgBouncerINI(t, pgbouncerINI)
	worker, pipe := workerConst(t, "workerMaxConns"), workerConst(t, "pipelineMaxConns")
	got := pgb.serverPool("nava", "nava_worker")
	if need := worker + pipe + healthProbeConns; need > got {
		t.Errorf("worker pool %d + pipeline pool %d + probe %d = %d > PgBouncer nava/nava_worker pool_size %d",
			worker, pipe, healthProbeConns, need, got)
	}
	if _, ok := pgb.UserPoolSize["nava_worker"]; !ok {
		t.Error("[users] nava_worker has no pool_size: the worker would fall back to default_pool_size")
	}
}

// TestTenantListPoolSizing (TICK-1489, ADR-016 D1): nava_tenant_list is capped
// at 2 on its own line, or it would get default_pool_size and break the budget
// once nava-onboard opens its list pool (P16-03).
func TestTenantListPoolSizing(t *testing.T) {
	t.Parallel()
	if got := parsePgBouncerINI(t, pgbouncerINI).UserPoolSize["nava_tenant_list"]; got != 2 {
		t.Errorf("[users] nava_tenant_list pool_size = %d, want 2", got)
	}
}

// TestRekeyPoolSizing (TICK-1664, ADR-023 D14): nava_rekey is capped at 2 on
// its own line. No service opens it, so the budget does not count it; the
// pool must still fit beside the running stack, because nava-secrets runs then.
func TestRekeyPoolSizing(t *testing.T) {
	t.Parallel()
	pgb := parsePgBouncerINI(t, pgbouncerINI)
	const want = 2
	if got := pgb.UserPoolSize["nava_rekey"]; got != want {
		t.Errorf("[users] nava_rekey pool_size = %d, want %d", got, want)
	}
	if _, total := connectionBudget(t, loadComposeServices(t, budgetCompose), pgb); total+want > 247 {
		t.Errorf("budget %d + nava_rekey %d is over the 247 connections of docs/budgets.md", total, want)
	}
}

// portalPool is nava_portal's PgBouncer pool (ADR-017 D3, TICK-1534).
const portalPool = 5

// TestPortalPoolSizing: nava_portal is capped at portalPool on its own line,
// nava-portal opens it (TICK-1536), and the budget is the one in the docs.
func TestPortalPoolSizing(t *testing.T) {
	t.Parallel()
	pgb := parsePgBouncerINI(t, pgbouncerINI)
	if got := pgb.UserPoolSize["nava_portal"]; got != portalPool {
		t.Errorf("[users] nava_portal pool_size = %d, want %d", got, portalPool)
	}
	svcs := loadComposeServices(t, budgetCompose)
	lines, total := connectionBudget(t, svcs, pgb)
	if !slices.ContainsFunc(lines, func(l budgetLine) bool { return strings.Contains(l.What, "nava_portal") }) {
		t.Error("no service opens the nava_portal pool")
	}
	if total != 245 {
		t.Errorf("connection budget with nava_portal = %d, want the 245 of docs/budgets.md", total)
	}
}

type budgetLine struct {
	What string
	N    int
}

// connectionBudget lists every ceiling and its total.
func connectionBudget(t *testing.T, svcs map[string]composeService, pgb pgbouncerConfig) ([]budgetLine, int) {
	t.Helper()
	var lines []budgetLine
	// PgBouncer pairs: every postgres:// URL in a service's environment that
	// points at the pooler. A pair is one server pool however many services
	// or replicas share it.
	pairs := map[[2]string]bool{}
	entries := map[string]bool{}
	for name, s := range svcs {
		for k, v := range s.Environment {
			u, err := url.Parse(envString(v))
			if err != nil || u.Scheme != "postgres" || u.Hostname() != "pgbouncer" {
				continue
			}
			db := strings.TrimPrefix(u.Path, "/")
			if _, ok := pgb.DBPoolSize[db]; !ok {
				t.Errorf("%s %s: PgBouncer has no [databases] entry %q", name, k, db)
			}
			pairs[[2]string{db, u.User.Username()}] = true
			entries[db] = true
		}
	}
	keys := make([][2]string, 0, len(pairs))
	for p := range pairs {
		keys = append(keys, p)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i][0]+"/"+keys[i][1] < keys[j][0]+"/"+keys[j][1] })
	// An entry with max_db_connections opens no more than that, whatever
	// its roles' pools and its auth_query pool add up to: it is counted once,
	// at the smaller of the two.
	perDB := map[string]int{}
	for _, p := range keys {
		if _, capped := pgb.DBMaxConns[p[0]]; capped {
			perDB[p[0]] += pgb.serverPool(p[0], p[1])
			continue
		}
		lines = append(lines, budgetLine{"pgbouncer " + p[0] + "/" + p[1], pgb.serverPool(p[0], p[1])})
	}
	dbs := make([]string, 0, len(entries))
	for db := range entries {
		dbs = append(dbs, db)
	}
	sort.Strings(dbs)
	for _, db := range dbs {
		if limit, capped := pgb.DBMaxConns[db]; capped {
			n := min(perDB[db]+pgb.serverPool(db, pgb.AuthUser), limit)
			lines = append(lines, budgetLine{fmt.Sprintf("pgbouncer %s (max_db_connections %d)", db, limit), n})
			continue
		}
		lines = append(lines, budgetLine{"pgbouncer " + db + "/" + pgb.AuthUser + " (auth_query)", pgb.serverPool(db, pgb.AuthUser)})
	}
	kc, err := strconv.Atoi(envString(svcs["keycloak"].Environment["KC_DB_POOL_MAX_SIZE"]))
	if err != nil {
		t.Fatalf("keycloak KC_DB_POOL_MAX_SIZE: %v", err)
	}
	lines = append(lines, budgetLine{"keycloak KC_DB_POOL_MAX_SIZE", kc * replicas(svcs["keycloak"])})
	per, n := temporalCeiling(t)
	lines = append(lines, budgetLine{fmt.Sprintf("temporal-server %d services x %d", n, per), per * n * replicas(svcs["temporal-server"])})
	lines = append(lines, budgetLine{"migrate (goose, one-shot)", 1}, budgetLine{"temporal-schema (one-shot)", 1})
	total := 0
	for _, l := range lines {
		total += l.N
	}
	return lines, total
}

// TestConnectionBudgetFits: the configured ceilings add up.
func TestConnectionBudgetFits(t *testing.T) {
	t.Parallel()
	svcs := loadComposeServices(t, budgetCompose)
	pgb := parsePgBouncerINI(t, pgbouncerINI)
	cmd := svcs["postgres"].Command
	maxConn := postgresSetting(t, cmd, "max_connections", 100)
	reserved := postgresSetting(t, cmd, "superuser_reserved_connections", defaultSuperuserReserved)
	lines, total := connectionBudget(t, svcs, pgb)
	for _, l := range lines {
		t.Logf("%4d  %s", l.N, l.What)
	}
	t.Logf("%4d  total; max_connections %d - reserved %d = %d", total, maxConn, reserved, maxConn-reserved)
	if total > maxConn-reserved {
		t.Errorf("connection ceilings total %d > max_connections %d - superuser_reserved_connections %d: "+
			"raise max_connections in compose.yaml and deploy/compose/compose.ci.yaml, and docs/budgets.md", total, maxConn, reserved)
	}
	// compose.ci.yaml replaces the postgres command; it must keep the setting.
	ci := loadComposeServices(t, budgetComposeCI)
	if got := postgresSetting(t, ci["postgres"].Command, "max_connections", 100); got != maxConn {
		t.Errorf("compose.ci.yaml postgres max_connections = %d, compose.yaml has %d", got, maxConn)
	}
}

// TestAllocatorPoolSizing (ADR-005 A5): PgBouncer's nava_alloc server pool is
// the allocator pool's width times the nava-core replicas, and nothing else
// widens it.
func TestAllocatorPoolSizing(t *testing.T) {
	t.Parallel()
	svcs := loadComposeServices(t, budgetCompose)
	pgb := parsePgBouncerINI(t, pgbouncerINI)
	want := allocatorMaxConns(t) * replicas(svcs["nava-core"])
	if got := pgb.serverPool("nava_alloc", "nava_app"); got != want {
		t.Errorf("PgBouncer nava_alloc/nava_app pool = %d, want allocatorMaxConns x nava-core replicas = %d", got, want)
	}
	if _, ok := pgb.UserPoolSize["nava_app"]; ok {
		t.Error("[users] nava_app pool_size would override nava_alloc's pool_size (PgBouncer takes the user's first)")
	}
}

// TestCountPoolSizing (TICK-1099): nava-core's list count pool reaches
// PostgreSQL through a PgBouncer entry of its own, whose server pool is the
// count pool's width times the nava-core replicas. On the nava entry a list
// waiting for its count's connection would hold one of the connections it
// waits for.
func TestCountPoolSizing(t *testing.T) {
	t.Parallel()
	svcs := loadComposeServices(t, budgetCompose)
	pgb := parsePgBouncerINI(t, pgbouncerINI)
	u, err := url.Parse(envString(svcs["nava-core"].Environment["NAVA_COUNT_DATABASE_URL"]))
	if err != nil || u.Hostname() != "pgbouncer" || strings.TrimPrefix(u.Path, "/") != "nava_count" || u.User.Username() != "nava_app" {
		t.Fatalf("nava-core NAVA_COUNT_DATABASE_URL = %v (%v); want nava_app at pgbouncer/nava_count", u, err)
	}
	want := goConst(t, countPoolGo, "countMaxConns") * replicas(svcs["nava-core"])
	if got := pgb.serverPool("nava_count", "nava_app"); got != want {
		t.Errorf("PgBouncer nava_count/nava_app pool = %d, want countMaxConns x nava-core replicas = %d", got, want)
	}
}

// TestConnectionBudgetCountsPrecedence: the sizing rule is PgBouncer's
// (user, then entry, then default), so a [users] cap is what is counted.
func TestConnectionBudgetCountsPrecedence(t *testing.T) {
	t.Parallel()
	c := pgbouncerConfig{DefaultPoolSize: 20, DBPoolSize: map[string]int{"nava": -1, "nava_alloc": 4}, UserPoolSize: map[string]int{"r": 5}}
	for _, tc := range []struct {
		db, role string
		want     int
	}{{"nava", "x", 20}, {"nava_alloc", "x", 4}, {"nava", "r", 5}, {"nava_alloc", "r", 5}} {
		if got := c.serverPool(tc.db, tc.role); got != tc.want {
			t.Errorf("serverPool(%s, %s) = %d, want %d", tc.db, tc.role, got, tc.want)
		}
	}
}

// TestSlotEntryIsSessionPooled (TICK-1208 review): the schema backfill's
// slots are session advisory locks, so the worker takes them through
// PgBouncer's nava_slots entry, which must be session-pooled (a transaction
// pool would keep a lock on a pooled server connection after Close, and hand
// it to another job), must not be the worker's own nava entry, and must have
// room for every held slot and at least one try more.
func TestSlotEntryIsSessionPooled(t *testing.T) {
	t.Parallel()
	pgb := parsePgBouncerINI(t, pgbouncerINI)
	if mode := pgb.DBPoolMode["nava_slots"]; mode != "session" {
		t.Fatalf("PgBouncer nava_slots pool_mode = %q, want session", mode)
	}
	if pgb.PoolMode != "transaction" || pgb.DBPoolMode["nava"] != "" {
		t.Errorf("the nava entry is no longer the transaction pool (pool_mode %q, nava %q): re-check this test", pgb.PoolMode, pgb.DBPoolMode["nava"])
	}
	for _, file := range []string{budgetCompose, "compose.test.yaml"} {
		for name, s := range loadComposeServices(t, file) {
			slot, ok := s.Environment["NAVA_SCHEMA_BACKFILL_SLOT_DATABASE_URL"]
			if _, worker := s.Environment["NAVA_TEMPORAL_ADDRESS"]; !worker || !strings.Contains(name, "worker") {
				continue
			}
			if !ok {
				t.Errorf("%s %s: no NAVA_SCHEMA_BACKFILL_SLOT_DATABASE_URL; the worker refuses to start", file, name)
				continue
			}
			u, err := url.Parse(envString(slot))
			if err != nil || u.Hostname() != "pgbouncer" || strings.TrimPrefix(u.Path, "/") != "nava_slots" {
				t.Errorf("%s %s: the slot URL is not pgbouncer/nava_slots", file, name)
			}
			slots := 4 // schemabackfill.DefaultSlots
			if v, ok := s.Environment["NAVA_SCHEMA_BACKFILL_CONCURRENCY"]; ok {
				if slots, err = strconv.Atoi(envString(v)); err != nil {
					t.Fatalf("%s %s: NAVA_SCHEMA_BACKFILL_CONCURRENCY: %v", file, name, err)
				}
			}
			if limit, ok := pgb.DBMaxConns["nava_slots"]; !ok || limit <= slots {
				t.Errorf("%s %s: nava_slots max_db_connections %d must be above the %d held slots", file, name, limit, slots)
			}
		}
	}
}
