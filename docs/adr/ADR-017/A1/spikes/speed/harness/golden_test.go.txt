package main

// The list and count SQL of every case, as the engine renders it. The files in
// sql/golden are what the Technical Architect checks before the CPU slot; the
// harness times store.List with the same queries (cells.go). Rewrite them with
// go test ./bench/adr017-a1-speed -run Golden -update

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/portalsession"
	"github.com/Navaladi2019/TicketingSystem/internal/records/pipeline"
)

var update = flag.Bool("update", false, "rewrite sql/golden")

func golden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("sql", "golden", name+".sql")
	if *update {
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got != strings.ReplaceAll(string(want), "\r\n", "\n") {
		t.Errorf("%s differs from the engine's SQL:\n%s", path, got)
	}
}

func TestGoldenListSQL(t *testing.T) {
	compiled, err := metadata.Compile(ticketDefinition())
	if err != nil {
		t.Fatal(err)
	}
	tenant, def := id("tenant0"), id("def0")
	names := map[string]string{tenant.String(): "the tenant", def.String(): "the ticket type", id("group0/0").String(): "the rare group"}
	for _, c := range companies {
		names[companyID(c.C).String()] = "K, the company with " + c.Size + " tickets"
		names[personID(c.C, 0).String()] = "me, its member"
	}
	args := func(as []any) string {
		var b strings.Builder
		for i, a := range as {
			v := fmt.Sprint(a)
			if n, ok := names[strings.Trim(v, "[]")]; ok {
				v = n
			}
			fmt.Fprintf(&b, "-- $%d = %s\n", i+1, v)
		}
		return b.String()
	}
	seen := map[string]bool{}
	for _, c := range listCells() {
		if c.Case == 1 && c.Company != 1 {
			continue // the same SQL for another company
		}
		afters := map[string][]byte{"page": nil}
		if slices.Contains(c.Pages, 20) {
			afters["page20"] = []byte(`{"s":"updated_at","d":true,"v":"2026-11-01 00:00:00+00","i":"00000000-0000-7000-8000-000000000001"}`)
		}
		for kind, after := range afters {
			q, err := c.query(compiled, tenant, def, after)
			if err != nil {
				t.Fatal(err)
			}
			if len(q.Branches) != 2 || !q.BudgetCount {
				t.Errorf("%s: %d branches, budget %v; want the two arms under the count budget", c.Name, len(q.Branches), q.BudgetCount)
			}
			sql, as, err := pipeline.PageStatement(q)
			if err != nil {
				t.Fatal(err)
			}
			golden(t, c.Name+"-"+kind, args(as)+sql+";\n")
			if kind == "page" {
				golden(t, c.Name+"-count", args(append([]any{q.TenantID, q.DefinitionID}, q.Args...))+pipeline.CountStatement(q)+";\n")
			}
			seen[c.Name] = true
		}
	}
	if len(seen) != 10 {
		t.Errorf("%d cells written, want 10", len(seen))
	}
}

// Without K the SQL is today's: one branch, the own arm.
func TestNoCompanyKeepsTodaysSQL(t *testing.T) {
	compiled, err := metadata.Compile(ticketDefinition())
	if err != nil {
		t.Fatal(err)
	}
	tenant, def := id("tenant0"), id("def0")
	q, err := listCells()[0].queryFor(compiled, tenant, def, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(q.Branches) != 0 || strings.Contains(q.Where, "shared_customer_id") {
		t.Errorf("no company: %d branches, where %s", len(q.Branches), q.Where)
	}
}

func TestGoldenSessionSQL(t *testing.T) {
	sql := func(st portalsession.PGStore) (string, string) {
		a, b := st.SpikeSQL()
		return a + ";\n", b + ";\n"
	}
	today, _ := sql(portalsession.PGStore{})
	rights, _ := sql(portalsession.PGStore{SpikeRights: true})
	b1, b2 := sql(portalsession.PGStore{SpikeRights: true, SpikeSplit: true})
	c, _ := sql(portalsession.PGStore{SpikeRights: true, SpikeLateMoves: true})
	bc1, bc2 := sql(portalsession.PGStore{SpikeRights: true, SpikeSplit: true, SpikeLateMoves: true})
	a, _ := sql(portalsession.PGStore{SpikeRights: true, SpikePlanned: true})
	ac, _ := sql(portalsession.PGStore{SpikeRights: true, SpikePlanned: true, SpikeLateMoves: true})
	ad, _ := sql(portalsession.PGStore{SpikeRights: true, SpikePlanned: true, SpikeMerged: true})
	golden(t, "case6-session-A", a)
	golden(t, "case6-session-AD", ad)
	golden(t, "case6-session-AC", ac)
	if todayA, _ := sql(portalsession.PGStore{SpikePlanned: true}); todayA != today {
		t.Error("A changes today's check")
	}
	golden(t, "case6-session-today", today)
	golden(t, "case6-session-with-rights", rights)
	golden(t, "case6-session-B-first", b1)
	golden(t, "case6-session-B-second", b2)
	golden(t, "case6-session-C", c)
	golden(t, "case6-session-BC-second", bc2)
	golden(t, "case6-move-C", portalsession.SpikeMoveSQL+";\n")
	golden(t, "case4-move-allowed", portalsession.SpikeMoveAllowedSQL+";\n")
	golden(t, "case4-create-lock", lockSharingSQL+";\n")
	golden(t, "case4-create-company", companySQL+";\n")
	if bc1 != b1 {
		t.Error("B with C has another first statement than B")
	}
	if c == rights || bc2 == b2 || strings.Contains(c+bc2, "move_states") {
		t.Error("C still reads the states")
	}
}
