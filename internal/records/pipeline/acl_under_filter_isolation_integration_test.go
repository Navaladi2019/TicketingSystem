//go:build integration

// TICK-1303 (ADR-010-A5 A5-9 item 4, D-11A5-2): tenant B cannot move tenant
// A's filter probe, A's count-shape choice, A's rows or A's total by writing
// rfv_text rows that carry A's field id and A's value. Written by the
// Security & Multi-Tenancy Reviewer.
package pipeline_test

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/records/pipeline"
)

// probeTenantPredicate is the explicit tenant predicate of the probe's f
// columns, and driverTenantPredicate the one of driver F.
const probeTenantPredicate = "FROM rfv_text WHERE tenant_id = $1::uuid AND "

var driverTenantPredicate = regexp.MustCompile(`acl_fv\.tenant_id = \$\d+::uuid AND `)

// stripProbeTenant is stmt with the f columns' tenant predicate removed: RLS
// alone must then hold.
func stripProbeTenant(t *testing.T, stmt string) string {
	t.Helper()
	out := strings.ReplaceAll(stmt, probeTenantPredicate, "FROM rfv_text WHERE ")
	if out == stmt {
		t.Fatalf("the probe has no %q to remove: update this test with the statement", probeTenantPredicate)
	}
	return out
}

// stripDriverTenant removes driver F's tenant predicate from every F driver of q.
func stripDriverTenant(t *testing.T, q pipeline.ListQuery) pipeline.ListQuery {
	t.Helper()
	q.CountDrivers = slices.Clone(q.CountDrivers)
	stripped := 0
	for i, d := range q.CountDrivers {
		if d.Col != "id" {
			continue
		}
		from := driverTenantPredicate.ReplaceAllString(d.From, "")
		if from == d.From {
			t.Fatalf("driver F has no tenant predicate to remove: %s", d.From)
		}
		q.CountDrivers[i].From = from
		stripped++
	}
	if stripped == 0 {
		t.Fatal("the count has no F driver")
	}
	return q
}

// filterView is what tenant A sees of one filtered list: the probe's f and
// m' (plain and folded), whether F drives the count, the page's ids and the
// count statement's total.
type filterView struct {
	f, m, foldedF, foldedM int64
	driven                 bool
	ids                    []uuid.UUID
	total                  int64
}

// A5-9 item 4. Tenant A has 6,000 tickets under H, 100 of them holding
// branch = "ou-9103", so the probe picks F (f = 100, m' = 6,000). Tenant B then
// writes, under A's field id and with A's value, 3,000 rfv_text rows on its
// own records (enough to push f past F* if they were counted) and 500 on A's
// record ids that do not hold the value (enough to add rows and total if they
// were joined). A's view must not move, run twice: as rendered, and with the
// explicit tenant_id removed from the probe and from driver F, so RLS alone
// holds the boundary.
func TestUnderListFilterCrossTenant(t *testing.T) {
	e := migrated(t)
	w := seedShapeWorld(t, e, 6000)
	ctx := context.Background()
	w.setEstimate(t, e, -1) // K* = KStarMin
	field := w.textField(t, e, "branch")
	match := authz.MatchFilter{FieldID: field, Value: "ou-9103"}
	hot := fmt.Sprintf(`org_unit_id = '%s'`, w.unit["H"])
	w.hold(t, e, field, match.Value, 0, 100, hot)
	mustExec(t, e.super, `ANALYZE rfv_text`)
	pol := w.of("H")
	units := []string{w.unit["H"].String()}

	look := func(strip bool) filterView {
		t.Helper()
		var v filterView
		inTx(t, e, w.tenant, func(tx pgx.Tx) error {
			probe := authz.FilterProbeStatement(authz.KStarMin, 1)
			folded := authz.FilterFoldedStatement(authz.KStarMin, 1)
			if strip {
				probe, folded = stripProbeTenant(t, probe), stripProbeTenant(t, folded)
			}
			if err := tx.QueryRow(ctx, probe, w.tenant, units, w.def, field, match.Value).Scan(&v.f, &v.m); err != nil {
				return fmt.Errorf("probe: %w", err)
			}
			var n int64
			var fm *int64
			if err := tx.QueryRow(ctx, folded, w.tenant, units, w.def, int64(1), int64(20_222), field, match.Value).Scan(&n, &v.foldedF, &fm); err != nil {
				return fmt.Errorf("folded probe: %w", err)
			}
			if fm != nil {
				v.foldedM = *fm
			}
			bound, err := authz.ResolveUnder(ctx, tx, underDoc(t, pol), w.u1)
			if err != nil {
				return err
			}
			shapes, err := authz.ChooseListShapes(ctx, tx, bound, w.u1, w.def, 51, match)
			if err != nil {
				return err
			}
			read := authz.ReadListShaped(bound, w.u1, "r", 2, shapes)
			v.driven = slices.ContainsFunc(read.Drivers, func(d authz.RegionDriver) bool { return d.Col == "id" })
			if !v.driven {
				// Force F so the driver is still exercised (and stripped).
				read = authz.ReadListShaped(bound, w.u1, "r", 2, authz.FixedListShapes(authz.ShapeWalk).WithFilterCount(match))
			}
			q := w.filteredQuery(read, 100000, match)
			if strip {
				q = stripDriverTenant(t, q)
			}
			page, err := pipeline.List(ctx, tx, q)
			if err != nil {
				return err
			}
			for _, r := range page.Records {
				v.ids = append(v.ids, r.ID)
			}
			v.ids = sortedUUIDs(v.ids)
			v.total = countOf(ctx, t, tx, q)
			return nil
		})
		return v
	}

	before := look(false)
	if before.f != 100 || before.m != 6000 || before.foldedF != 100 || before.foldedM != 6000 || !before.driven ||
		len(before.ids) != 100 || before.total != 100 {
		t.Fatalf("A before B: f %d, m' %d, folded f %d, m' %d, F %v, %d rows, total %d; want 100, 6000, 100, 6000, true, 100, 100",
			before.f, before.m, before.foldedF, before.foldedM, before.driven, len(before.ids), before.total)
	}

	// Tenant B: a tree with A's unit ids, its own type, records under A's H id.
	other := seedTenantWith(t, e, aclDefinition())
	w.units(t, e, other.id, w.unit)
	rebuildClosure(t, e)
	w.add(t, e, other.id, "H", 3000)
	var bDef uuid.UUID
	if err := e.super.QueryRow(ctx, `SELECT id FROM entity_definitions WHERE tenant_id = $1 AND key = $2`, other.id, aclKey).Scan(&bDef); err != nil {
		t.Fatal(err)
	}
	// B registers a field with A's field id. The key is (tenant_id, id), so it
	// is accepted; if a later key refuses it, the refusal must be a key one.
	if _, err := e.super.Exec(ctx, `INSERT INTO record_index_fields (tenant_id, id, entity_definition_id, field_key, value_type, state, requested_version)
		VALUES ($1, $2, $3, 'branch', 'text', 'ready', 1)`, other.id, field, bDef); err != nil {
		var pg *pgconn.PgError
		if !errors.As(err, &pg) || pg.Code != "23505" {
			t.Fatalf("B's record_index_fields row with A's field id: %v, want success or a unique violation", err)
		}
		t.Logf("B's record_index_fields row with A's field id refused by %s", pg.ConstraintName)
	}
	// B's rows under A's field id with A's value: on its own 3,000 records,
	// and (past the foreign key) on 500 of A's records that lack the value.
	replicaExec(t, e, `INSERT INTO rfv_text (tenant_id, field_id, record_id, ord, value)
		SELECT tenant_id, $2, id, 0, $3 FROM records WHERE tenant_id = $1 ORDER BY id LIMIT 3000`, other.id, field, match.Value)
	replicaExec(t, e, `INSERT INTO rfv_text (tenant_id, field_id, record_id, ord, value)
		SELECT $4, $2, r.id, 0, $3 FROM records r WHERE r.tenant_id = $1 AND r.org_unit_id = $5
			AND NOT EXISTS (SELECT 1 FROM rfv_text v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND v.field_id = $2)
		ORDER BY r.id LIMIT 500`, w.tenant, field, match.Value, other.id, w.unit["H"])
	if n := count(t, e.super, `SELECT count(*) FROM rfv_text WHERE tenant_id = $1 AND field_id = $2 AND value = $3`, other.id, field, match.Value); n != 3500 {
		t.Fatalf("B holds %d rfv_text rows with A's field id and value, want 3500", n)
	}
	mustExec(t, e.super, `ANALYZE rfv_text`)

	// The fixture is potent: with no tenant predicate and no RLS (the
	// superuser) B's rows push f past F*, which would flip A's choice.
	var leaked, leakedM int64
	if err := e.super.QueryRow(ctx, stripProbeTenant(t, authz.FilterProbeStatement(authz.KStarMin, 1)), w.tenant, units, w.def, field, match.Value).
		Scan(&leaked, &leakedM); err != nil {
		t.Fatal(err)
	}
	if leaked <= authz.FStar {
		t.Fatalf("without a tenant predicate or RLS f is %d, want > %d: the fixture does not test anything", leaked, authz.FStar)
	}

	for _, strip := range []bool{false, true} {
		name := "as rendered"
		if strip {
			name = "tenant_id removed, RLS alone"
		}
		after := look(strip)
		if after.f != before.f || after.m != before.m || after.foldedF != before.foldedF || after.foldedM != before.foldedM {
			t.Errorf("%s: A's probe moved: f %d -> %d, m' %d -> %d, folded f %d -> %d, folded m' %d -> %d", name,
				before.f, after.f, before.m, after.m, before.foldedF, after.foldedF, before.foldedM, after.foldedM)
		}
		if after.driven != before.driven {
			t.Errorf("%s: A's choice moved: F %v -> %v", name, before.driven, after.driven)
		}
		if !slices.Equal(after.ids, before.ids) {
			t.Errorf("%s: A's rows moved: %d -> %d", name, len(before.ids), len(after.ids))
		}
		if after.total != before.total {
			t.Errorf("%s: A's total moved: %d -> %d", name, before.total, after.total)
		}
	}
}
