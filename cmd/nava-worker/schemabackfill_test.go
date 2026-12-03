package main

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Navaladi2019/TicketingSystem/internal/schemabackfill"
)

// The worker registers schema.backfill (TICK-920) with workflows on, and its
// seven activities on every build, on the worker that polls schema-backfill.
func TestRegisterSchemaBackfill(t *testing.T) {
	acts := []string{schemabackfill.SlotActivity, schemabackfill.AdmittedActivity, schemabackfill.BarrierActivity,
		schemabackfill.FillActivity, schemabackfill.PageActivity, schemabackfill.EndActivity, schemabackfill.R6Activity}
	r := &recordingRegistry{}
	registerSchemaBackfill(r, &schemabackfill.Activities{}, &schemabackfill.Workflow{}, true)
	if want := []string{schemabackfill.WorkflowType}; !slices.Equal(r.workflows, want) {
		t.Errorf("workflows %v, want %v", r.workflows, want)
	}
	if !slices.Equal(r.activities, acts) {
		t.Errorf("activities %v, want %v", r.activities, acts)
	}
	r = &recordingRegistry{}
	registerSchemaBackfill(r, &schemabackfill.Activities{}, &schemabackfill.Workflow{}, false)
	if len(r.workflows) != 0 || !slices.Equal(r.activities, acts) {
		t.Errorf("%s=off: workflows %v activities %v, want none and %v", WorkflowsEnv, r.workflows, r.activities, acts)
	}
}

// The pool's and the slots' entries, as compose.yaml sets them.
const (
	testPoolURL = "postgres://nava_worker:pw-secret@pgbouncer:5432/nava?sslmode=disable"
	testSlotURL = "postgres://nava_worker:pw-secret@pgbouncer:5432/nava_slots?sslmode=disable"
)

func TestSchemaBackfillConfig(t *testing.T) {
	env := func(m map[string]string) func(string) (string, bool) {
		with := map[string]string{SchemaBackfillSlotDatabaseURLEnv: testSlotURL}
		for k, v := range m {
			with[k] = v
		}
		return func(k string) (string, bool) { v, ok := with[k]; return v, ok }
	}
	s, err := schemaBackfillConfig(env(nil), testPoolURL)
	if err != nil || s.concurrency != 4 || s.r6After != 7*24*time.Hour || s.pauseStart != nil {
		t.Fatalf("defaults = %+v, %v; want 4 and 168h", s, err)
	}
	if s.slotConn == nil || s.slotConn.Database != "nava_slots" || s.slotConn.Host != "pgbouncer" {
		t.Fatalf("slot connection = %+v, want pgbouncer/nava_slots", s.slotConn)
	}
	s, err = schemaBackfillConfig(env(map[string]string{SchemaBackfillConcurrencyEnv: "1", SchemaBackfillR6AfterEnv: "5s"}), testPoolURL)
	if err != nil || s.concurrency != 1 || s.r6After != 5*time.Second {
		t.Fatalf("set = %+v, %v; want 1 and 5s", s, err)
	}
	for v, want := range map[string]time.Duration{"0s": 0, "0": 0, "250ms": 250 * time.Millisecond, "4s": 4 * time.Second} {
		s, err = schemaBackfillConfig(env(map[string]string{SchemaBackfillPauseStartEnv: v}), testPoolURL)
		if err != nil || s.pauseStart == nil || *s.pauseStart != want {
			t.Errorf("pause start %q = %+v, %v; want %v", v, s.pauseStart, err, want)
		}
	}
	for _, bad := range []map[string]string{
		{SchemaBackfillConcurrencyEnv: "0"}, {SchemaBackfillConcurrencyEnv: "x"}, {SchemaBackfillConcurrencyEnv: "65"},
		{SchemaBackfillR6AfterEnv: "7d"}, {SchemaBackfillR6AfterEnv: "1ms"},
		{SchemaBackfillPauseStartEnv: "-1s"}, {SchemaBackfillPauseStartEnv: "5s"}, {SchemaBackfillPauseStartEnv: "x"},
	} {
		if _, err := schemaBackfillConfig(env(bad), testPoolURL); err == nil {
			t.Errorf("%v accepted", bad)
		}
	}
}

// The slot URL (TICK-1208 review) is required, must parse, and must not be
// NAVA_DATABASE_URL's entry, the transaction pool, where a slot would never
// be freed and two jobs could share one. No error quotes a URL.
func TestSchemaBackfillSlotURLIsRequiredAndSessionPooled(t *testing.T) {
	for name, c := range map[string]struct {
		slot, want string
	}{
		"unset":           {"", SchemaBackfillSlotDatabaseURLEnv + " (a session-pooled entry"},
		"malformed":       {"postgres://nava_worker:pw-secret@[::1", "not a valid PostgreSQL connection string"},
		"the pool's nava": {"postgres://nava_worker:pw-secret@pgbouncer:5432/nava?sslmode=disable", "names the same entry as NAVA_DATABASE_URL"},
	} {
		t.Run(name, func(t *testing.T) {
			lookup := func(k string) (string, bool) {
				if k == SchemaBackfillSlotDatabaseURLEnv && c.slot != "" {
					return c.slot, true
				}
				return "", false
			}
			_, err := schemaBackfillConfig(lookup, testPoolURL)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err = %v, want one saying %q", err, c.want)
			}
			if strings.Contains(err.Error(), "pw-secret") {
				t.Errorf("the error quotes the URL: %v", err)
			}
		})
	}
	// Another database on the same pooler, or another host, is accepted.
	for _, ok := range []string{testSlotURL, "postgres://nava_worker:pw@db.internal:5432/nava?sslmode=disable"} {
		if _, err := schemaBackfillConfig(func(k string) (string, bool) {
			return ok, k == SchemaBackfillSlotDatabaseURLEnv
		}, testPoolURL); err != nil {
			t.Errorf("%s refused: %v", strings.SplitN(ok, "@", 2)[1], err)
		}
	}
}
