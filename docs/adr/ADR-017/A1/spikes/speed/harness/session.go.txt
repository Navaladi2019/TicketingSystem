package main

// Case 6: the session check, today's and with the caller's company rights, for
// people in no group, in 1 and in 10. Beside RFC-059's one statement it times
// the candidates A, B and C of TICK-1919 (portalsession.PGStore).

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Navaladi2019/TicketingSystem/internal/externalaccess"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/db"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/portalsession"
	"github.com/Navaladi2019/TicketingSystem/internal/portalcookie"
	"github.com/Navaladi2019/TicketingSystem/internal/records/pipeline"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// checker is one way to run the session check.
type checker struct {
	Name  string
	Store portalsession.PGStore
}

// checkers are today's check and the ones with the rights, planned on every
// request and planned once (A). The first of each half is what its others are
// compared with. B, and C without A, run only if every is set: TICK-1919 dropped
// them after the 1% run.
func checkers(plain, prepared *pgxpool.Pool, every bool) []checker {
	var out []checker
	for _, planned := range []bool{false, true} {
		pool, a := plain, ""
		if planned {
			pool, a = prepared, "A"
		}
		add := func(name string, st portalsession.PGStore) {
			st.Pool, st.SpikePlanned = pool, planned
			out = append(out, checker{name, st})
		}
		today, rfc := "today", "RFC-059"
		if planned {
			today, rfc = "today, planned once", "A"
		}
		add(today, portalsession.PGStore{})
		add(rfc, portalsession.PGStore{SpikeRights: true})
		if every {
			add(plus(a, "B"), portalsession.PGStore{SpikeRights: true, SpikeSplit: true})
		}
		if every || planned {
			add(plus(a, "C"), portalsession.PGStore{SpikeRights: true, SpikeLateMoves: true})
		}
		if planned {
			add("A+D", portalsession.PGStore{SpikeRights: true, SpikeMerged: true})
		}
		if every {
			add(plus(a, "B+C"), portalsession.PGStore{SpikeRights: true, SpikeSplit: true, SpikeLateMoves: true})
		}
	}
	return out
}

func plus(a, b string) string {
	if a == "" {
		return b
	}
	return a + "+" + b
}

// caller is one person whose session is checked.
type caller struct {
	Name             string
	Tenant, Identity uuid.UUID
	Person           uuid.UUID
	Host             string
	Types            int   // the types they have rights on
	States           int   // groups, for the sum of the states
	Limit            int64 // more pages allowed, 0 for the size's own limit
}

func (e *env) callers() []caller {
	big := func(name string, company, types, groups int) caller {
		return caller{Name: name, Tenant: e.tenant, Identity: id(fmt.Sprintf("identity%d/0", company)), Person: personID(company, 0), Host: portalH, Types: types, States: groups}
	}
	return []caller{big("company doesn't share", 26, 0, 0), big("no group", 23, 0, 0), big("1 group", 24, 20, 1), big("10 groups", 25, 20, 10),
		{Name: "small tenant, 1 group", Tenant: tenantID(1), Identity: id("smallidentity0"), Person: id("smallperson0"), Host: "small.portal.example", Types: 1, States: 1}}
}

func (p caller) token() portalcookie.Token {
	return portalcookie.Token{TenantID: p.Tenant, TokenHash: sha256.Sum256([]byte("session" + p.Identity.String()))}
}

// signIn makes p's session, or makes it new again.
func (p caller) signIn(ctx context.Context, super *pgx.Conn) error {
	tok := p.token()
	_, err := super.Exec(ctx, `INSERT INTO external_session (tenant_id, token_hash, identity_id, created_at, expires_at, idle_at)
		VALUES ($1, $2, $3, now(), now() + interval '100 hours', now())
		ON CONFLICT (tenant_id, token_hash) DO UPDATE SET created_at = now(), expires_at = excluded.expires_at, idle_at = now()`, p.Tenant, tok.TokenHash[:], p.Identity)
	return err
}

// fillRights gives every group a right with n states of length bytes on every
// type, written in random group order, as edits over months would leave them.
func fillRights(ctx context.Context, super *pgx.Conn, n, length int) error {
	_, err := super.Exec(ctx, fmt.Sprintf(`INSERT INTO external_customer_group_right SELECT g.tenant_id, g.id, t.id, true, spike_states(%d, %d, g.id::text || t.key)
		FROM (SELECT * FROM external_customer_group ORDER BY md5(id::text || 'order')) g
		CROSS JOIN LATERAL (SELECT id, key FROM entity_definitions WHERE tenant_id = g.tenant_id ORDER BY key) t`, n, length))
	return err
}

func execAll(ctx context.Context, c *pgx.Conn, qs ...string) error {
	for _, q := range qs {
		if _, err := c.Exec(ctx, q); err != nil {
			return fmt.Errorf("%.60s: %w", q, err)
		}
	}
	return nil
}

type sessionCell struct {
	Size, When, Caller, Check string
	Time                      dist
	Pages, MorePages          int64
	More50, More95            float64 // than today's check, planned alike
	AsIs50, AsIs95            float64 // than today's check as it is now
	Judged, Pass              bool
}

func (e *env) session(ctx context.Context) error {
	super, err := e.connect(ctx, e.platform, "")
	if err != nil {
		return err
	}
	defer func() { _ = super.Close(ctx) }()
	plain, err := e.pool(ctx, e.platform, 1, nil)
	if err != nil {
		return err
	}
	defer plain.Close()
	prepared, err := e.poolWith(ctx, e.platform, 1, nil, portalsession.SpikePrepare)
	if err != nil {
		return err
	}
	defer prepared.Close()
	probe, err := e.probe(ctx, plain)
	if err != nil {
		return err
	}
	all := checkers(plain, prepared, e.every)
	var cells []sessionCell
	r := result{Probe: probe, Notes: []string{"Round trip of `SELECT 1`, p50 / p95: " + probe.String() + " ms.",
		"The limits, 0.5 ms at p50 and 1 ms at p95, are judged on \"more than today\", where today's check is planned as often as the row's. All checks of a cell run in turns.",
		"A: planned once per connection, with a guard against plans made on small tables. C: the states are read by a move (case6-move). D: the rights are added up by type in SQL. B, only with -every: the rights in a second statement."},
		Table: [][]string{{"States a right holds", "When", "Person", "Check", "p50 / p95 ms", "More than today, planned alike", "More than today's as it is", "Pages", "More pages", "Page limit", "Result"}}}
	for _, size := range []struct {
		name       string
		n, len     int
		pages      int64
		alsoEdited bool
	}{{"5 of 9 bytes", 5, 9, 50, false}, {"20 of 50 bytes (the cap)", 20, 50, 130, true}} {
		if err := execAll(ctx, super, "TRUNCATE external_customer_group_right"); err != nil {
			return err
		}
		if err := fillRights(ctx, super, size.n, size.len); err != nil {
			return err
		}
		if err := execAll(ctx, super, "VACUUM (ANALYZE) external_customer_group_right"); err != nil {
			return err
		}
		for _, when := range []string{"after a vacuum", "right after an edit"} {
			edited := when == "right after an edit"
			if edited && !size.alsoEdited {
				continue
			}
			for _, p := range e.callers() {
				if err := p.signIn(ctx, super); err != nil {
					return err
				}
				if edited {
					if p.Types == 0 {
						continue // no rights to edit
					}
					if _, err := super.Exec(ctx, "UPDATE external_customer_group_right SET can_reply = NOT can_reply WHERE group_id IN (SELECT group_id FROM external_customer_group_member WHERE principal_id = $1)", p.Person); err != nil {
						return err
					}
				}
				times, err := e.checkInTurns(ctx, all, p, size.n)
				if err != nil {
					return fmt.Errorf("%s: %w", p.Name, err)
				}
				var base sessionCell
				var asIs dist
				for k, c := range all {
					cell := sessionCell{Size: size.name, When: when, Caller: p.Name, Check: c.Name, Time: distOf(times[k])}
					file := fmt.Sprintf("case6-%dstates-%s-%s", size.n, p.Name, c.Name)
					if edited {
						file += "-edited"
					}
					if cell.Pages, err = e.sessionPages(ctx, c.Store, p, file); err != nil {
						return fmt.Errorf("%s: %w", file, err)
					}
					if k == 0 {
						asIs = cell.Time
					}
					cell.AsIs50, cell.AsIs95 = cell.Time.P50-asIs.P50, cell.Time.P95-asIs.P95
					row := []string{cell.Size, when, p.Name, c.Name, cell.Time.String()}
					if !c.Store.SpikeRights {
						base = cell
						cells = append(cells, cell)
						r.Table = append(r.Table, append(row, "", fmt.Sprintf("%.2f / %.2f", cell.AsIs50, cell.AsIs95), strconv.FormatInt(cell.Pages, 10), "", "", ""))
						continue
					}
					cell.More50, cell.More95, cell.MorePages = cell.Time.P50-base.Time.P50, cell.Time.P95-base.Time.P95, cell.Pages-base.Pages
					var misses []string
					if cell.More50 > 0.5 || cell.More95 > 1 {
						misses = append(misses, "time")
					}
					if cell.MorePages > size.pages {
						misses = append(misses, "pages")
					}
					cell.Judged, cell.Pass = !edited, len(misses) == 0
					res := "recorded"
					if cell.Judged {
						res = verdict(cell.Pass)
						if !cell.Pass {
							res += ": " + strings.Join(misses, ", ")
						}
					}
					cells = append(cells, cell)
					r.Table = append(r.Table, append(row, fmt.Sprintf("%.2f / %.2f", cell.More50, cell.More95), fmt.Sprintf("%.2f / %.2f", cell.AsIs50, cell.AsIs95),
						strconv.FormatInt(cell.Pages, 10), strconv.FormatInt(cell.MorePages, 10), strconv.FormatInt(size.pages, 10), res))
				}
			}
		}
	}
	r.Cells = cells
	if err := e.save("case6", r); err != nil {
		return err
	}
	if err := e.moveStates(ctx, super); err != nil {
		return fmt.Errorf("the move of candidate C: %w", err)
	}
	return e.stalePlan(ctx, super)
}

// checkInTurns times every checker for p. Each round starts one later, so none
// always runs after the same other.
func (e *env) checkInTurns(ctx context.Context, all []checker, p caller, states int) ([][]time.Duration, error) {
	times := make([][]time.Duration, len(all))
	for i := range e.warm + e.runs {
		for j := range all {
			k := (i + j) % len(all)
			d, s, err := check(ctx, all[k].Store, p)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", all[k].Name, err)
			}
			types, moves := 0, 0
			if all[k].Store.SpikeRights {
				types = p.Types
				if !all[k].Store.SpikeLateMoves {
					moves = types * p.States * states
				}
			}
			got := 0
			for _, r := range s.Rights {
				got += len(r.Move)
			}
			if len(s.Rights) != types || got != moves {
				return nil, fmt.Errorf("%s: rights on %d types with %d states, want %d and %d", all[k].Name, len(s.Rights), got, types, moves)
			}
			if i >= e.warm {
				times[k] = append(times[k], d)
			}
		}
	}
	return times, nil
}

func check(ctx context.Context, st portalsession.PGStore, p caller) (time.Duration, portalsession.Session, error) {
	start := time.Now()
	s, why, found, err := st.Check(ctx, p.token(), p.Host)
	d := time.Since(start)
	if err != nil || !found || why != "" {
		return d, s, fmt.Errorf("session check: found %v, refused %q, %w", found, why, err)
	}
	return d, s, nil
}

// sessionPages is what st's statements read for p, and keeps their plans. With
// candidate A it explains the connection's own prepared statement and plan.
func (e *env) sessionPages(ctx context.Context, st portalsession.PGStore, p caller, name string) (pages int64, err error) {
	tok := p.token()
	first, second := st.SpikeSQL()
	err = tenancy.InTenantTx(ctx, st.Pool, p.Tenant, func(tx pgx.Tx) error {
		before, _ := st.SpikeSettings()
		for _, set := range before {
			if _, err := tx.Exec(ctx, set); err != nil {
				return err
			}
		}
		var text []string
		one := func(sql, literals string, args ...any) error {
			if st.SpikePlanned {
				sql, args = "EXECUTE "+portalsession.SpikeStatement(sql)+literals, nil
			}
			rows, err := tx.Query(ctx, "EXPLAIN (ANALYZE, BUFFERS) "+sql, args...)
			if err != nil {
				return err
			}
			lines, err := pgx.CollectRows(rows, pgx.RowTo[string])
			if err != nil {
				return err
			}
			text = append(text, lines...)
			n, err := explainJSON(ctx, tx, "ANALYZE, BUFFERS", sql, args)
			pages += n.buffers()
			return err
		}
		if err := one(first, fmt.Sprintf(`('%s', '\x%x', '%s')`, p.Tenant, tok.TokenHash, p.Host), p.Tenant, tok.TokenHash[:], p.Host); err != nil {
			return err
		}
		if second != "" {
			var company uuid.UUID
			var shares bool
			if err := tx.QueryRow(ctx, "SELECT c.id, c.share_tickets FROM external_identity i JOIN external_customer c ON c.tenant_id = i.tenant_id AND c.id = i.customer_id WHERE i.tenant_id = $1 AND i.principal_id = $2", p.Tenant, p.Person).Scan(&company, &shares); err != nil {
				return err
			}
			if shares {
				if err := one(second, fmt.Sprintf("('%s', '%s', '%s')", p.Tenant, p.Person, company), p.Tenant, p.Person, company); err != nil {
					return err
				}
			}
		}
		file := strings.NewReplacer(" ", "-", ",", "", "'", "", "+", "").Replace(name) + ".txt"
		return os.WriteFile(filepath.Join(e.out, "plans", file), []byte(strings.Join(text, "\n")+"\n"), 0o644)
	})
	return pages, err
}

// tenGroups is the caller in 10 groups.
func (e *env) tenGroups() caller {
	for _, c := range e.callers() {
		if c.Name == "10 groups" {
			return c
		}
	}
	panic("no caller in 10 groups")
}

// moveStates times a move with candidate C's read in its transaction and
// without: person 0 of company 25, in 10 groups at the cap, on their own
// tickets, because the prototype has no company arm for a move. The read is
// planned each time, as every statement of a move is now, or once.
func (e *env) moveStates(ctx context.Context, super *pgx.Conn) error {
	s, err := e.sideWith(ctx, e.platform, portalsession.SpikePrepare)
	if err != nil {
		return err
	}
	p := e.tenGroups()
	if err := p.signIn(ctx, super); err != nil {
		return err
	}
	who := identity.Principal{TenantID: e.tenant, PrincipalID: p.Person, Kind: identity.PrincipalKindExternal, ExternalMethod: externalaccess.MethodEmail}
	kinds := []struct {
		name  string
		read  bool
		store portalsession.PGStore
	}{{name: "as today"}, {"with C's read, planned each time", true, portalsession.PGStore{}}, {"with C's read, planned once", true, portalsession.PGStore{SpikePlanned: true}}}
	ds, reads := make([][]time.Duration, len(kinds)), make([][]time.Duration, len(kinds))
	for i := range e.warm + e.runs {
		for j := range kinds {
			k := (i + j) % len(kinds)
			made, _, err := e.create(ctx, s, who, true, i)
			if err != nil {
				return err
			}
			var read time.Duration
			start := time.Now()
			if err := tenancy.InTenantTx(ctx, s.pool, e.tenant, func(tx pgx.Tx) error {
				if kinds[k].read {
					t := time.Now()
					states, err := kinds[k].store.SpikeMoveStates(ctx, tx, p.token(), e.def)
					read = time.Since(t)
					if err != nil || len(states) != 200 {
						return fmt.Errorf("%d states, want 200: %w", len(states), err)
					}
				}
				_, err := s.pipe.Write(ctx, tx, pipeline.Command{Op: pipeline.OpUpdate, EntityKey: entityKey, RecordID: made.RecordID, ExpectedVersion: made.Version,
					Data: map[string]any{"state": "in_progress"}, Actor: who, Source: pipeline.SourceUser, Transition: true})
				return err
			}); err != nil {
				return err
			}
			d := time.Since(start)
			if i >= e.warm {
				ds[k], reads[k] = append(ds[k], d), append(reads[k], read)
			}
		}
	}
	base := distOf(ds[0])
	r := result{Table: [][]string{{"Move of a ticket", "p50 / p95 ms", "More at p50 (limit 1, case 4)", "The read alone, p50 / p95 ms", "Result"}, {kinds[0].name, base.String(), "", "", ""}},
		Notes: []string{"10 groups, 20 states of 50 bytes each, all different. The limit is case 4's for a move, 1 ms at p50; what section 6 itself adds to a move is in case 4 and counts towards the same limit."}}
	cells := []dist{base}
	for k := 1; k < len(kinds); k++ {
		d := distOf(ds[k])
		cells = append(cells, d, distOf(reads[k]))
		r.Table = append(r.Table, []string{kinds[k].name, d.String(), fmt.Sprintf("%.2f", d.P50-base.P50), distOf(reads[k]).String(), verdict(d.P50-base.P50 <= 1)})
	}
	r.Cells = cells
	return e.save("case6-move", r)
}

// pgbouncer shows, untimed, that candidate A works through PgBouncer in
// transaction mode: more clients than server connections, the right answers,
// and one plan kept for each statement on each server connection.
func (e *env) pgbouncer(ctx context.Context) error {
	super, err := e.connect(ctx, e.platform, "")
	if err != nil {
		return err
	}
	defer func() { _ = super.Close(ctx) }()
	const clients, rounds = 8, 25
	cfg, err := pgxpool.ParseConfig(os.Getenv("SPIKE_BOUNCER_URL"))
	if err != nil {
		return err
	}
	cfg.MaxConns, cfg.MinConns = clients, clients
	cfg.ConnConfig.DefaultQueryExecMode = pgx.QueryExecModeExec
	cfg.ConnConfig.Tracer = db.ParseFailureCloser{} // as db.NewPool installs it (TICK-550)
	cfg.AfterConnect = portalsession.SpikePrepare
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return err
	}
	defer pool.Close()
	// The states as the last case 6 left them: 20 of 50 bytes.
	callers := e.callers()
	for _, p := range callers {
		if err := p.signIn(ctx, super); err != nil {
			return err
		}
	}
	var planned []checker
	for _, c := range checkers(pool, pool, true) {
		if c.Store.SpikePlanned {
			planned = append(planned, c)
		}
	}
	saved := [2]int{e.warm, e.runs}
	e.warm, e.runs = 0, rounds
	defer func() { e.warm, e.runs = saved[0], saved[1] }()
	errs := make(chan error, clients)
	for k := range clients {
		go func() {
			_, err := e.checkInTurns(ctx, planned, callers[k%len(callers)], 20)
			errs <- err
		}()
	}
	for range clients {
		if err := <-errs; err != nil {
			return err
		}
	}
	r := result{Table: [][]string{{"Server process", "Statement", "Generic plans used", "Custom plans"}},
		Notes: []string{fmt.Sprintf("%d clients at once, %d rounds of %d checks each, no error and the expected rights every time.", clients, rounds, len(planned))}}
	servers := map[int32]bool{}
	for range 200 { // until every server connection was seen
		if err := tenancy.InTenantTx(ctx, pool, e.tenant, func(tx pgx.Tx) error {
			rows, err := tx.Query(ctx, "SELECT pg_backend_pid(), name, generic_plans, custom_plans FROM pg_prepared_statements WHERE statement LIKE '%external_session s%' AND generic_plans + custom_plans > 0 ORDER BY name")
			if err != nil {
				return err
			}
			var pid int32
			var name string
			var generic, custom int64
			seen := false
			_, err = pgx.ForEachRow(rows, []any{&pid, &name, &generic, &custom}, func() error {
				if !servers[pid] {
					seen = true
					r.Table = append(r.Table, []string{strconv.Itoa(int(pid)), name, strconv.FormatInt(generic, 10), strconv.FormatInt(custom, 10)})
				}
				return nil
			})
			if seen {
				servers[pid] = true
			}
			return err
		}); err != nil {
			return err
		}
	}
	if len(servers) == 0 {
		return fmt.Errorf("no prepared statement of the check on any server connection")
	}
	r.Notes = append(r.Notes, fmt.Sprintf("%d server connections seen.", len(servers)))
	return e.save("case6-pgbouncer", r)
}

// stalePlan is candidate A's risk: a connection plans the check while the
// rights table is empty, the table grows, and nothing has analyzed it yet.
func (e *env) stalePlan(ctx context.Context, super *pgx.Conn) error {
	// The settings change comes first, because it drops cached plans.
	if err := execAll(ctx, super, "ALTER TABLE external_customer_group_right SET (autovacuum_enabled = false)", "TRUNCATE external_customer_group_right", "VACUUM (ANALYZE) external_customer_group_right"); err != nil {
		return err
	}
	plain, err := e.pool(ctx, e.platform, 1, nil)
	if err != nil {
		return err
	}
	defer plain.Close()
	prepared, err := e.poolWith(ctx, e.platform, 1, nil, portalsession.SpikePrepare)
	if err != nil {
		return err
	}
	defer prepared.Close()
	p := e.tenGroups()
	if err := p.signIn(ctx, super); err != nil {
		return err
	}
	// Its own connection, because a connection keeps one plan of a statement.
	unguarded, err := e.poolWith(ctx, e.platform, 1, nil, portalsession.SpikePrepare)
	if err != nil {
		return err
	}
	defer unguarded.Close()
	all := append(checkers(plain, prepared, e.every),
		checker{"A without the guard", portalsession.PGStore{Pool: unguarded, SpikeRights: true, SpikePlanned: true, SpikeUnguarded: true}})
	warm, runs := e.warm, e.runs
	e.warm, e.runs = min(warm, 5), min(runs, 50) // the check without the guard takes long
	defer func() { e.warm, e.runs = warm, runs }()
	for _, c := range all {
		for range 10 {
			if _, _, err := check(ctx, c.Store, p); err != nil {
				return err
			}
		}
	}
	if err := fillRights(ctx, super, 20, 50); err != nil {
		return err
	}
	r := result{Table: [][]string{{"Rights table", "Check", "p50 / p95 ms", "Pages"}},
		Notes: []string{"Recorded. A person in 10 groups at the cap. The connection first ran each check 10 times while the table was empty. Autovacuum is off here, so the first half lasts; with section 6's settings it ends at the next autovacuum."}}
	for _, when := range []string{"grown from empty, not analyzed", "then vacuumed and analyzed"} {
		if when != "grown from empty, not analyzed" {
			if err := execAll(ctx, super, "VACUUM (ANALYZE) external_customer_group_right"); err != nil {
				return err
			}
		}
		times, err := e.checkInTurns(ctx, all, p, 20)
		if err != nil {
			return err
		}
		for k, c := range all {
			if !c.Store.SpikeRights {
				continue
			}
			pages, err := e.sessionPages(ctx, c.Store, p, "case6-stale-"+strings.Fields(when)[0]+"-"+c.Name)
			if err != nil {
				return err
			}
			r.Table = append(r.Table, []string{when, c.Name, distOf(times[k]).String(), strconv.FormatInt(pages, 10)})
		}
	}
	if err := execAll(ctx, super, "ALTER TABLE external_customer_group_right RESET (autovacuum_enabled)"); err != nil {
		return err
	}
	return e.save("case6-stale", r)
}
