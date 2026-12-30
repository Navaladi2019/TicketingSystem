//go:build integration

package pipeline_test

import "testing"

// Apply's half of TestRetryCannotBorrowAnotherTenantsKey: a row of tenant A that
// names tenant B's run in write_key_run_id. B's step stored one way out and A's
// record earns the other, so an answer read from B's row would show.
func TestRetryApplyCannotBorrowAnotherTenantsKey(t *testing.T) {
	x := newRetryFixture(t)
	ofB := x
	ofB.f = seedTenantWith(t, x.e, pausedDefinition())
	for name, tc := range map[string]struct {
		openB, openA bool
		toB, toA     string
		versions     int64 // what A's step adds to its record's version
	}{
		"B was refused, A is saved": {openA: true, toB: "note", toA: "done", versions: 1},
		"B was saved, A is refused": {openB: true, toB: "done", toA: "note"},
	} {
		t.Run(name, func(t *testing.T) {
			victim := ofB.firstRun(t)
			if tc.openB {
				victim.open(t)
			}
			victim.wantStep(t, "close", tc.toB)
			beforeB := victim.footprint(t)

			first := x.firstRun(t)
			if tc.openA {
				first.open(t)
			}
			first.fail(t, "close")
			before := first.footprint(t)
			retry := first.retry(t, "close", victim.run)
			retry.wantStep(t, "close", tc.toA)
			retry.wantStep(t, "close", tc.toA)
			if got := first.footprint(t); got.version != before.version+tc.versions || got.writeKeys != before.writeKeys+1 {
				t.Errorf("tenant A's record %+v, before %+v: want %d writes and one key", got, before, tc.versions)
			}
			if n := retry.keyRows(t, victim.run, "close"); n != 1 {
				t.Errorf("%d rows of tenant A under the key with its own tenant, want 1", n)
			}
			if got := victim.footprint(t); got != beforeB {
				t.Errorf("tenant B's record %+v, want %+v", got, beforeB)
			}
			if n := victim.keyRows(t, victim.run, "close"); n != 1 {
				t.Errorf("%d rows under tenant B's key, want 1", n)
			}
		})
	}
}
