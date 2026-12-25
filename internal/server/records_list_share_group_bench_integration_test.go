//go:build integration

package server_test

import (
	"context"
	"crypto/md5"
	"fmt"
	neturl "net/url"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/records/pipeline"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// shareArmBudgetMS is the records-list budget (PLAN-003 S10). TICK-654 may
// not relax it.
const shareArmBudgetMS = 50.0

// TICK-654 bench, not a test of behaviour: the mine list (UNION ALL of
// ReadBranches, the shipped form) for a caller in one group holding 1k, 3k, 5k, 7k, 10k,
// 50k or 200k record shares, as req1 (whose requester rows fill the page and the
// capped count before the share arm runs) and as share-only (no requester or
// assignee rows: the share arm produces every row, the worst case), on P3-01's 800k shape plus
// scratch/tick-654/large_groups.sql. Page and count statements, page 1 and
// page 20, medians of 7 warm EXPLAIN (ANALYZE, BUFFERS) runs as nava_app.
// A median over shareArmBudgetMS fails the test. Skipped unless
// NAVA_TICK654_URL names the superuser URL of the seeded database;
// NAVA_TICK654_PLANS=1 prints the plans. See scratch/tick-654/README.md.
func TestShareArmLargeGroupBench(t *testing.T) {
	url := os.Getenv("NAVA_TICK654_URL")
	if url == "" {
		t.Skip("NAVA_TICK654_URL is not set")
	}
	plans := os.Getenv("NAVA_TICK654_PLANS") == "1"
	runs := 7
	ctx := context.Background()
	u, err := neturl.Parse(url)
	mineMust(err)
	u.User = neturl.UserPassword("nava_app", "bench-pw-nava_app")
	pool, err := pgxpool.New(ctx, u.String())
	mineMust(err)
	t.Cleanup(pool.Close)
	tenant := uuid.MustParse("809d4580-aaed-4156-5abc-38d58f77f840")
	def := uuid.MustParse("22a88e5c-3a76-b13d-e14d-5bdef46b3dc2")
	callers := []struct {
		name string
		id   uuid.UUID
	}{
		{"req1", uuid.MustParse("fccbb3fd-048d-a9ac-ec41-5c1548c480a0")},
		{"share-only", shareArmMD5UUID("share-only")},
	}
	pol := &authz.Policy{Version: 1, Document: authz.ConvertFormat1([]authz.Rule{{ID: "mine", Ops: []string{authz.OpRead}, Who: authz.Subject{Requester: true, Assignee: true, Shared: true}}})}

	shareArmIndexSizes(ctx, t, pool, tenant)
	for _, c := range callers {
		for _, size := range []string{"1k", "3k", "5k", "7k", "10k", "50k", "200k"} {
			group := shareArmMD5UUID("big/" + size)
			n := shareCount(ctx, pool, tenant, group)
			if n == 0 {
				t.Fatalf("group big/%s holds no shares: run scratch/tick-654/large_groups.sql", size)
			}
			p := identity.Principal{TenantID: tenant, PrincipalID: c.id, Kind: identity.PrincipalKindUser, Groups: []uuid.UUID{group}}
			cursor := minePage20(ctx, pool, tenant, def, pol, p)
			for _, page := range []int{1, 20} {
				q := mineQuery(tenant, def, pol, p, true)
				if page == 20 {
					q.Keyset = "(r.updated_at, r.id) < ($" + fmt.Sprint(2+len(q.Args)+1) + "::timestamptz, $" + fmt.Sprint(2+len(q.Args)+2) + "::uuid)"
					q.KeysetArgs = []any{cursor.ts, cursor.id}
				}
				pageSQL, pageArgs, err := pipeline.PageStatement(q)
				mineMust(err)
				countArgs := append([]any{tenant, def}, q.Args...)
				if plans {
					fmt.Printf("\n=== %s group %s (%d shares) page %d: page statement (EXPLAIN ANALYZE, BUFFERS)\n", c.name, size, n, page)
				}
				pg := mineExplain(ctx, pool, tenant, pageSQL, pageArgs, runs, plans)
				if plans {
					fmt.Printf("\n=== %s group %s (%d shares) page %d: count statement (EXPLAIN ANALYZE, BUFFERS)\n", c.name, size, n, page)
				}
				ct := mineExplain(ctx, pool, tenant, pipeline.CountStatement(q), countArgs, runs, plans)
				fmt.Printf("%-10s group %-4s %6d shares page %-2d page stmt median %7.2f ms (min %.2f), count stmt median %7.2f ms (min %.2f)\n",
					c.name, size, n, page, pg.med, pg.min, ct.med, ct.min)
				if pg.med > shareArmBudgetMS || ct.med > shareArmBudgetMS {
					t.Errorf("%s group %s page %d: over the %.0f ms budget (page %.2f ms, count %.2f ms)", c.name, size, page, shareArmBudgetMS, pg.med, ct.med)
				}
			}
		}
	}
}

// shareArmMD5UUID is PostgreSQL's md5(s)::uuid, as large_groups.sql writes the ids:
// the raw digest, with no version bits.
func shareArmMD5UUID(s string) uuid.UUID {
	sum := md5.Sum([]byte(s))
	id, err := uuid.FromBytes(sum[:])
	mineMust(err)
	return id
}

func shareCount(ctx context.Context, pool *pgxpool.Pool, tenant, group uuid.UUID) int {
	var n int
	mineMust(tenancy.InTenantTx(ctx, pool, tenant, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT count(*) FROM record_shares WHERE tenant_id = $1 AND principal_kind = 'group' AND principal_id = $2`,
			tenant, group).Scan(&n)
	}))
	return n
}

// shareArmIndexSizes prints the size of record_shares and each of its
// indexes, the storage side of the index decision.
func shareArmIndexSizes(ctx context.Context, t *testing.T, pool *pgxpool.Pool, tenant uuid.UUID) {
	t.Helper()
	mineMust(tenancy.InTenantTx(ctx, pool, tenant, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT c.relname, pg_size_pretty(pg_relation_size(c.oid))
			FROM pg_class c WHERE c.oid = 'record_shares'::regclass
			   OR c.oid IN (SELECT indexrelid FROM pg_index WHERE indrelid = 'record_shares'::regclass)
			ORDER BY c.relkind DESC, c.relname`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var name, size string
			if err := rows.Scan(&name, &size); err != nil {
				return err
			}
			fmt.Printf("size %-32s %s\n", name, size)
		}
		return rows.Err()
	}))
}
