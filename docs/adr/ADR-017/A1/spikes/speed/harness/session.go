//go:build ignore

package main

// Case 6: the session check, today's and with the caller's company rights in
// the same statement, for a person in no group, in 1 and in 10.

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Navaladi2019/TicketingSystem/internal/platform/portalsession"
	"github.com/Navaladi2019/TicketingSystem/internal/portalcookie"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

func (e *env) session(ctx context.Context) error {
	super, err := e.connect(ctx, e.platform, "")
	if err != nil {
		return err
	}
	defer func() { _ = super.Close(ctx) }()
	pool, err := e.pool(ctx, e.platform, 1, nil)
	if err != nil {
		return err
	}
	defer pool.Close()
	probe, err := e.probe(ctx, pool)
	if err != nil {
		return err
	}
	people := []struct{ groups, company int }{{0, 23}, {1, 24}, {10, 25}}
	token := func(company int) portalcookie.Token {
		return portalcookie.Token{TenantID: e.tenant, TokenHash: sha256.Sum256([]byte("session" + strconv.Itoa(company)))}
	}
	type cell struct {
		Size, When        string
		Groups            int
		Today, WithRights dist
		PagesToday, Pages int64
		Judged, Pass      bool
	}
	var cells []cell
	r := result{Probe: probe, Notes: []string{"Round trip of `SELECT 1`, p50 / p95: " + probe.String() + " ms.", "\"More\" is the check with the rights less today's check, run in turns. Limits: 0.5 ms at p50, 1 ms at p95."},
		Table: [][]string{{"States a right holds", "When", "Groups", "Today, p50 / p95 ms", "With rights, p50 / p95 ms", "More, p50 / p95 ms", "Pages today", "More pages", "Page limit", "Result"}}}
	for _, size := range []struct {
		name       string
		n, len     int
		pages      int64
		alsoEdited bool
	}{{"5 of 9 bytes", 5, 9, 50, false}, {"20 of 50 bytes (the cap)", 20, 50, 130, true}} {
		// Written in random group order, as edits over months would leave them.
		for _, q := range []string{
			"TRUNCATE external_customer_group_right",
			fmt.Sprintf(`INSERT INTO external_customer_group_right SELECT g.tenant_id, g.id, t.id, true, spike_states(%d, %d, g.id::text || t.key)
				FROM (SELECT * FROM external_customer_group ORDER BY md5(id::text || 'order')) g
				CROSS JOIN LATERAL (SELECT id, key FROM entity_definitions WHERE tenant_id = g.tenant_id ORDER BY key) t`, size.n, size.len),
			"VACUUM (ANALYZE) external_customer_group_right",
		} {
			if _, err := super.Exec(ctx, q); err != nil {
				return fmt.Errorf("%.60s: %w", q, err)
			}
		}
		for _, when := range []string{"after a vacuum", "right after an edit"} {
			edited := when == "right after an edit"
			if edited && !size.alsoEdited {
				continue
			}
			for _, p := range people {
				tok := token(p.company)
				if _, err := super.Exec(ctx, `INSERT INTO external_session (tenant_id, token_hash, identity_id, created_at, expires_at, idle_at)
					VALUES ($1, $2, $3, now(), now() + interval '100 hours', now())
					ON CONFLICT (tenant_id, token_hash) DO UPDATE SET created_at = now(), expires_at = excluded.expires_at, idle_at = now()`,
					e.tenant, tok.TokenHash[:], id(fmt.Sprintf("identity%d/0", p.company))); err != nil {
					return err
				}
				if edited {
					if _, err := super.Exec(ctx, "UPDATE external_customer_group_right SET can_reply = NOT can_reply WHERE group_id IN (SELECT group_id FROM external_customer_group_member WHERE principal_id = $1)", personID(p.company, 0)); err != nil {
						return err
					}
				}
				c := cell{Size: size.name, When: when, Groups: p.groups, Judged: !edited}
				today, rights := portalsession.PGStore{Pool: pool}, portalsession.PGStore{Pool: pool, SpikeRights: true}
				var a, b []time.Duration
				for i := range e.warm + e.runs {
					da, _, err := check(ctx, today, tok)
					if err != nil {
						return err
					}
					db, s, err := check(ctx, rights, tok)
					if err != nil {
						return err
					}
					want := 20
					if p.groups == 0 {
						want = 0
					}
					if len(s.Rights) != want {
						return fmt.Errorf("a person in %d groups has rights on %d types, want %d", p.groups, len(s.Rights), want)
					}
					if i >= e.warm {
						a, b = append(a, da), append(b, db)
					}
				}
				c.Today, c.WithRights = distOf(a), distOf(b)
				name := fmt.Sprintf("case6-%dstates-%dgroups", size.n, p.groups)
				if edited {
					name += "-edited"
				}
				if c.PagesToday, err = e.sessionPages(ctx, pool, "", false, tok); err != nil {
					return err
				}
				if c.Pages, err = e.sessionPages(ctx, pool, name, true, tok); err != nil {
					return err
				}
				more50, more95 := c.WithRights.P50-c.Today.P50, c.WithRights.P95-c.Today.P95
				var misses []string
				if more50 > 0.5 || more95 > 1 {
					misses = append(misses, "time")
				}
				if c.Pages-c.PagesToday > size.pages {
					misses = append(misses, "pages")
				}
				c.Pass = len(misses) == 0
				res := "recorded"
				if c.Judged {
					res = verdict(c.Pass)
					if !c.Pass {
						res += ": " + strings.Join(misses, ", ")
					}
				}
				cells = append(cells, c)
				r.Table = append(r.Table, []string{c.Size, c.When, strconv.Itoa(c.Groups), c.Today.String(), c.WithRights.String(), fmt.Sprintf("%.2f / %.2f", more50, more95),
					strconv.FormatInt(c.PagesToday, 10), strconv.FormatInt(c.Pages-c.PagesToday, 10), strconv.FormatInt(size.pages, 10), res})
			}
		}
	}
	r.Cells = cells
	return e.save("case6", r)
}

func check(ctx context.Context, st portalsession.PGStore, tok portalcookie.Token) (time.Duration, portalsession.Session, error) {
	start := time.Now()
	s, why, found, err := st.Check(ctx, tok, portalH)
	d := time.Since(start)
	if err != nil || !found || why != "" {
		return d, s, fmt.Errorf("session check: found %v, refused %q, %w", found, why, err)
	}
	return d, s, nil
}

func (e *env) sessionPages(ctx context.Context, pool *pgxpool.Pool, name string, rights bool, tok portalcookie.Token) (pages int64, err error) {
	args := []any{e.tenant, tok.TokenHash[:], portalH}
	err = tenancy.InTenantTx(ctx, pool, e.tenant, func(tx pgx.Tx) error {
		sql := portalsession.SpikeCheckSQL(rights)
		if name != "" {
			rows, err := tx.Query(ctx, "EXPLAIN (ANALYZE, BUFFERS) "+sql, args...)
			if err != nil {
				return err
			}
			lines, err := pgx.CollectRows(rows, pgx.RowTo[string])
			if err != nil {
				return err
			}
			if err := os.WriteFile(filepath.Join(e.out, "plans", name+".txt"), []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
				return err
			}
		}
		p, err := explainJSON(ctx, tx, "ANALYZE, BUFFERS", sql, args)
		pages = p.buffers()
		return err
	})
	return pages, err
}
