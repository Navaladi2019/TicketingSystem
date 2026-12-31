//go:build integration

// P19-03 (TICK-1576, ADR-019 D10, D11): the real EventSink against a real
// PostgreSQL under RLS, through the real pipeline as nava_app. A record
// trigger starts only when its when holds after the write; a save that sets
// an already-due date fires the date trigger in the write's transaction,
// once per (record, definition, date), keyed by cascade.ClaimStart so the
// start keeps the write's cause and depth (I9).

package pipeline_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/audit"
	"github.com/Navaladi2019/TicketingSystem/internal/outbox"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/config"
	"github.com/Navaladi2019/TicketingSystem/internal/records/pipeline"
	"github.com/Navaladi2019/TicketingSystem/internal/records/pipeline/eventsink"
)

// schemaDue is the incident type with a date property, end_date.
func schemaDue() string {
	return strings.Replace(schemaV1, `"summary": {"type": "string"}`,
		`"summary": {"type": "string"},
    "end_date": {"type": "string", "format": "date"}`, 1)
}

// dueNow is the sink's clock in most tests: 31 March 2027, midday UTC, so
// "today" is 2027-03-31 in a UTC tenant.
func dueNow() time.Time { return time.Date(2027, 3, 31, 12, 0, 0, 0, time.UTC) }

const (
	dueToday  = "2027-03-31"
	dueBefore = "2027-03-30"
	notDue    = "2027-04-01"
)

func dueSink(now time.Time) eventsink.Sink {
	return eventsink.Sink{Now: func() time.Time { return now }}
}

func seedDueTenant(t *testing.T, e env) tenantFixture {
	t.Helper()
	return seedTenantWith(t, e, definition(schemaDue()))
}

// publishBody publishes version 1 of definition def in each tenant of fs,
// triggered on on, with trigger as the body's trigger member, and returns the
// version id (one per tenant, in fs order).
func publishBody(t *testing.T, e env, def uuid.UUID, on, trigger string, fs ...tenantFixture) []uuid.UUID {
	t.Helper()
	body := `{"format": "v1", "trigger": ` + trigger + `}`
	var out []uuid.UUID
	for _, f := range fs {
		version := uuid.New()
		mustExec(t, e.super, `WITH v AS (INSERT INTO workflow_definition_versions (tenant_id, id, definition_id, version, body, body_sha256,
				step_ids, trigger_on, trigger_entity_definition_id, published_by)
				SELECT $1, $2, $3, 1, $4::text::json, sha256(convert_to($4::text, 'UTF8')), '{}', $5, d.id, $6
				FROM entity_definitions d WHERE d.tenant_id = $1 AND d.key = $7 RETURNING tenant_id, definition_id, version)
			INSERT INTO audit_log (tenant_id, id, domain, action, subject_type, subject_id, version_after, actor_system, source, content_sha256)
			SELECT tenant_id, gen_random_uuid(), 'config', 'publish', 'workflow_definition', definition_id, version, 'system', 'system', sha256(''::bytea) FROM v`,
			f.id, version, def, body, on, f.principal.PrincipalID, entityKey)
		out = append(out, version)
	}
	return out
}

// publishDue publishes a new date.due definition on end_date with offset and
// when (a condition tree, or "" for none) in f, and returns its ids.
func publishDue(t *testing.T, e env, f tenantFixture, offset, when string) (def, version uuid.UUID) {
	t.Helper()
	def = workflowDefinition(t, e, f)
	return def, publishBody(t, e, def, "date.due", dueTrigger(offset, when), f)[0]
}

func dueTrigger(offset, when string) string {
	tr := `{"on": "date.due", "entity": "incident", "field": "end_date", "offset": "` + offset + `"`
	if when != "" {
		tr += `, "when": ` + when
	}
	return tr + `}`
}

// publishRecord publishes a new record trigger on on with when ("" none).
func publishRecord(t *testing.T, e env, f tenantFixture, on, when string) (def, version uuid.UUID) {
	t.Helper()
	def = workflowDefinition(t, e, f)
	tr := `{"on": "` + on + `", "entity": "incident"`
	if when != "" {
		tr += `, "when": ` + when
	}
	return def, publishBody(t, e, def, on, tr+`}`, f)[0]
}

func eqWhen(path, value string) string {
	return `{"field": {"path": "` + path + `", "op": "eq", "value": "` + value + `"}}`
}

// fired is the outcome of every date_trigger_fired row of record and def,
// by due date.
func fired(t *testing.T, e env, tenant, record, def uuid.UUID) []string {
	t.Helper()
	rows, err := e.super.Query(context.Background(), `SELECT due_value::text || ' ' || outcome FROM date_trigger_fired
		WHERE tenant_id = $1 AND record_id = $2 AND definition_id = $3 ORDER BY due_value`, tenant, record, def)
	if err != nil {
		t.Fatal(err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func startsOf(t *testing.T, e env, tenant, version uuid.UUID) []interpRow {
	t.Helper()
	var out []interpRow
	for _, r := range interpRows(t, e, tenant, outbox.InterpreterKind) {
		if r.payload["definition_version_id"] == version.String() {
			out = append(out, r)
		}
	}
	return out
}

func recordCause(t *testing.T, e env, record uuid.UUID) outbox.Causation {
	t.Helper()
	var c outbox.Causation
	if err := e.super.QueryRow(context.Background(), `SELECT causation_origin_id, causation_depth FROM records WHERE id = $1`,
		record).Scan(&c.OriginID, &c.Depth); err != nil {
		t.Fatal(err)
	}
	return c
}

func dueUpdate(t *testing.T, e env, p *pipeline.Pipeline, f tenantFixture, r *pipeline.Result, patch map[string]any) {
	t.Helper()
	res, err := write(context.Background(), e, p, f.id, updateCmd(f, r.RecordID, r.Version, patch))
	if err != nil {
		t.Fatalf("update %v: %v", patch, err)
	}
	*r = res
}

func wfUpdate(f tenantFixture, r pipeline.Result, c outbox.Causation, key string, patch map[string]any) pipeline.Command {
	return pipeline.Command{Op: pipeline.OpUpdate, EntityKey: entityKey, RecordID: r.RecordID, ExpectedVersion: r.Version,
		Data: patch, Actor: f.system(), Source: pipeline.SourceWorkflow, Causation: c, IdempotencyKey: "wf:" + key}
}

// when on record.created and record.updated is tested on the values after the
// write: true starts, false starts nothing and audits nothing. A field the
// record holds only through the current version's default counts as that
// default. It is not edge-triggered (PLAN-019 C4).
func TestP1903_WhenOnRecordTriggers(t *testing.T) {
	e := migrated(t)
	f := seedTenant(t, e)
	p := newPipeline(e, eventsink.Sink{})

	_, onHigh := publishRecord(t, e, f, "record.created", eqWhen("/priority", "high"))
	high := mustCreate(t, e, p, f, map[string]any{"title": "a", "priority": "high"})
	low := mustCreate(t, e, p, f, map[string]any{"title": "b", "priority": "low"})
	if n := len(startsOf(t, e, f.id, onHigh)); n != 1 {
		t.Fatalf("%d starts of the when-high create trigger, want 1 (the high record)", n)
	}
	if got := startsOf(t, e, f.id, onHigh)[0].payload["record_id"]; got != high.RecordID.String() {
		t.Errorf("started on %s, want the high record %s", got, high.RecordID)
	}
	if n := entries(t, e, f.id, string(audit.ActionCascadeCycle)); n != 0 {
		t.Errorf("%d cascade_cycle entries, want 0: a false when audits nothing", n)
	}
	_ = low

	// channel exists only in v2, with default "email": a record written under
	// v1 has none stored, and its when sees the default.
	r := mustCreate(t, e, p, f, map[string]any{"title": "c"})
	publishV2(t, e, f)
	_, onEmail := publishRecord(t, e, f, "record.updated", eqWhen("/channel", "email"))
	_, onSMS := publishRecord(t, e, f, "record.updated", eqWhen("/channel", "sms"))
	dueUpdate(t, e, p, f, &r, map[string]any{"summary": "one"})
	if n := len(startsOf(t, e, f.id, onEmail)); n != 1 {
		t.Errorf("%d starts of when channel = email (the default), want 1", n)
	}
	if n := len(startsOf(t, e, f.id, onSMS)); n != 0 {
		t.Errorf("%d starts of when channel = sms, want 0", n)
	}
	// Each later write that leaves it true starts again.
	dueUpdate(t, e, p, f, &r, map[string]any{"summary": "two"})
	if n := len(startsOf(t, e, f.id, onEmail)); n != 2 {
		t.Errorf("%d starts after a second write that leaves when true, want 2", n)
	}
	if n := entries(t, e, f.id, string(audit.ActionCascadeCycle)); n != 0 {
		t.Errorf("%d cascade_cycle entries, want 0", n)
	}
	wantEveryRowHasItsCause(t, e, f.id)
}

// CI-19, the save half: a due date whose when is false is decided once, as
// skipped; making when true later starts nothing; a new due date is checked
// again.
func TestP1903_CI19_FalseWhenIsDecidedOnce(t *testing.T) {
	e := migrated(t)
	f := seedDueTenant(t, e)
	p := newPipeline(e, dueSink(dueNow()))
	d, v := publishDue(t, e, f, "P0D", eqWhen("/priority", "high"))

	r := mustCreate(t, e, p, f, map[string]any{"title": "a", "priority": "low", "end_date": dueToday})
	if got := fired(t, e, f.id, r.RecordID, d); !slices.Equal(got, []string{dueToday + " skipped"}) {
		t.Fatalf("fired %q, want [%s skipped]", got, dueToday)
	}
	dueUpdate(t, e, p, f, &r, map[string]any{"priority": "high"})
	if n := len(startsOf(t, e, f.id, v)); n != 0 {
		t.Fatalf("%d starts after when became true on the same date, want 0", n)
	}
	dueUpdate(t, e, p, f, &r, map[string]any{"end_date": dueBefore})
	if got := fired(t, e, f.id, r.RecordID, d); !slices.Equal(got, []string{dueBefore + " started", dueToday + " skipped"}) {
		t.Errorf("fired %q after a new due date", got)
	}
	if n := len(startsOf(t, e, f.id, v)); n != 1 {
		t.Errorf("%d starts after a new due date with when true, want 1", n)
	}
	wantEveryRowHasItsCause(t, e, f.id)
}

// CI-17, the edit half: a record already due but never fired (the trigger was
// published after it) is not started by an edit that leaves its date alone,
// nor by one that sends the same date again.
func TestP1903_CI17_EditThatKeepsTheDateStartsNothing(t *testing.T) {
	e := migrated(t)
	f := seedDueTenant(t, e)
	p := newPipeline(e, dueSink(dueNow()))
	r := mustCreate(t, e, p, f, map[string]any{"title": "a", "end_date": dueBefore})
	d, v := publishDue(t, e, f, "P0D", "")

	dueUpdate(t, e, p, f, &r, map[string]any{"title": "renamed"})
	dueUpdate(t, e, p, f, &r, map[string]any{"end_date": dueBefore})
	if n := len(startsOf(t, e, f.id, v)); n != 0 {
		t.Errorf("%d starts, want 0", n)
	}
	if got := fired(t, e, f.id, r.RecordID, d); len(got) != 0 {
		t.Errorf("fired %q, want none", got)
	}
}

// CI-16, the save half: the workflow a date started moves the date to another
// already-due date. The start is refused as a loop: one start, a refused row
// that stops the sweep from starting it later, one cascade_cycle entry.
func TestP1903_CI16_DateStartedWorkflowMovingItsDateIsRefused(t *testing.T) {
	e := migrated(t)
	f := seedDueTenant(t, e)
	p := newPipeline(e, dueSink(dueNow()))
	d, v := publishDue(t, e, f, "P0D", "")

	r := mustCreate(t, e, p, f, map[string]any{"title": "a", "end_date": dueToday})
	c := recordCause(t, e, r.RecordID)
	if _, err := write(context.Background(), e, p, f.id,
		wfUpdate(f, r, outbox.Causation{OriginID: c.OriginID, Depth: c.Depth + 1}, "run-1:move", map[string]any{"end_date": dueBefore})); err != nil {
		t.Fatalf("the workflow's write: %v, want it committed", err)
	}
	if n := len(startsOf(t, e, f.id, v)); n != 1 {
		t.Errorf("%d starts, want 1", n)
	}
	if got := fired(t, e, f.id, r.RecordID, d); !slices.Equal(got, []string{dueBefore + " refused", dueToday + " started"}) {
		t.Errorf("fired %q, want [%s refused, %s started]", got, dueBefore, dueToday)
	}
	if n := entries(t, e, f.id, string(audit.ActionCascadeCycle)); n != 1 {
		t.Errorf("%d cascade_cycle entries, want 1", n)
	}
	wantEveryRowHasItsCause(t, e, f.id)
}

// CI-11, the second half: a chain of runs, each setting a different
// already-due date on the next record, stops at or before the I9 depth limit:
// a save's start keeps the write's depth and never begins a new count.
func TestP1903_CI11_DueDateChainStopsAtTheDepthLimit(t *testing.T) {
	e := migrated(t)
	f := seedDueTenant(t, e)
	p := newPipeline(e, dueSink(dueNow()))
	_, v := publishDue(t, e, f, "P0D", "")
	limit := int(config.CascadeDepthLimit)

	recs := make([]pipeline.Result, limit+2)
	for i := 1; i < len(recs); i++ {
		recs[i] = mustCreate(t, e, p, f, map[string]any{"title": fmt.Sprintf("r%d", i)})
	}
	recs[0] = mustCreate(t, e, p, f, map[string]any{"title": "r0", "end_date": dueToday})
	origin := recordCause(t, e, recs[0].RecordID).OriginID

	depth := 1
	for ; depth < len(recs); depth++ {
		date := dueNow().AddDate(0, 0, -depth).Format(time.DateOnly)
		_, err := write(context.Background(), e, p, f.id, wfUpdate(f, recs[depth], outbox.Causation{OriginID: origin, Depth: int16(depth)},
			fmt.Sprintf("chain:%d", depth), map[string]any{"end_date": date}))
		if errors.Is(err, outbox.ErrCascadeTooDeep) {
			break
		}
		if err != nil {
			t.Fatalf("the write at depth %d: %v", depth, err)
		}
	}
	if depth > limit+1 {
		t.Fatalf("the chain ran to depth %d, past the limit %d", depth, limit)
	}
	starts := startsOf(t, e, f.id, v)
	for _, s := range starts {
		if s.origin != origin || int(s.depth) > limit {
			t.Errorf("a start at (%s, %d): want origin %s, depth at most %d", s.origin, s.depth, origin, limit)
		}
	}
	if len(starts) != depth {
		t.Errorf("%d starts, want %d: one per write below the limit", len(starts), depth)
	}
}

// A workflow or AI write that sets an already-due date starts with the
// write's own cause and depth: never a root claim (depth 0, a new origin),
// which would reset the loop limit (I9).
func TestP1903_SaveStartKeepsTheWritersCause(t *testing.T) {
	e := migrated(t)
	f := seedDueTenant(t, e)
	p := newPipeline(e, dueSink(dueNow()))
	_, v := publishDue(t, e, f, "P0D", "")
	ctx := context.Background()

	wf := mustCreate(t, e, p, f, map[string]any{"title": "wf"})
	wc := outbox.Causation{OriginID: uuid.New(), Depth: 3}
	if _, err := write(ctx, e, p, f.id, wfUpdate(f, wf, wc, "run-9:set", map[string]any{"end_date": dueToday})); err != nil {
		t.Fatal(err)
	}
	ai := mustCreate(t, e, p, f, map[string]any{"title": "ai"})
	ac := outbox.Causation{OriginID: uuid.New(), Depth: 2}
	ref := uuid.New().String()
	if _, err := write(ctx, e, p, f.id, pipeline.Command{Op: pipeline.OpUpdate, EntityKey: entityKey, RecordID: ai.RecordID,
		ExpectedVersion: ai.Version, Data: map[string]any{"end_date": dueToday}, Actor: f.principal, Source: pipeline.SourceAI,
		SourceRef: &ref, Causation: ac}); err != nil {
		t.Fatal(err)
	}
	want := map[string]outbox.Causation{wf.RecordID.String(): wc, ai.RecordID.String(): ac}
	starts := startsOf(t, e, f.id, v)
	if len(starts) != 2 {
		t.Fatalf("%d starts, want 2", len(starts))
	}
	for _, s := range starts {
		if w := want[s.payload["record_id"]]; s.origin != w.OriginID || s.depth != w.Depth {
			t.Errorf("start on %s at (%s, %d), want the write's (%s, %d)", s.payload["record_id"], s.origin, s.depth, w.OriginID, w.Depth)
		}
	}
	wantEveryRowHasItsCause(t, e, f.id)
}

// A date changed away and back starts once: the fired row of the first date
// is found again.
func TestP1903_DateChangedAwayAndBackStartsOnce(t *testing.T) {
	e := migrated(t)
	f := seedDueTenant(t, e)
	p := newPipeline(e, dueSink(dueNow()))
	d, v := publishDue(t, e, f, "P0D", "")

	r := mustCreate(t, e, p, f, map[string]any{"title": "a", "end_date": dueToday})
	dueUpdate(t, e, p, f, &r, map[string]any{"end_date": notDue})
	dueUpdate(t, e, p, f, &r, map[string]any{"end_date": dueToday})
	if n := len(startsOf(t, e, f.id, v)); n != 1 {
		t.Errorf("%d starts, want 1", n)
	}
	if got := fired(t, e, f.id, r.RecordID, d); !slices.Equal(got, []string{dueToday + " started"}) {
		t.Errorf("fired %q", got)
	}
}

// The same request twice with one idempotency key is one write: one fired row
// and one start.
func TestP1903_IdempotentReplayFiresOnce(t *testing.T) {
	e := migrated(t)
	f := seedDueTenant(t, e)
	p := newPipeline(e, dueSink(dueNow()))
	d, v := publishDue(t, e, f, "P0D", "")

	r := mustCreate(t, e, p, f, map[string]any{"title": "a"})
	cmd := wfUpdate(f, r, outbox.Causation{OriginID: uuid.New(), Depth: 1}, "run-1:due", map[string]any{"end_date": dueToday})
	for i := range 2 {
		if _, err := write(context.Background(), e, p, f.id, cmd); err != nil {
			t.Fatalf("attempt %d: %v", i+1, err)
		}
	}
	if n := len(startsOf(t, e, f.id, v)); n != 1 {
		t.Errorf("%d starts, want 1", n)
	}
	if got := fired(t, e, f.id, r.RecordID, d); len(got) != 1 {
		t.Errorf("fired %q, want one row", got)
	}
}

// failAfter runs the real sink and then fails, as a later step of the write
// would: nothing the sink wrote may survive.
type failAfter struct{ eventsink.Sink }

var errLater = errors.New("a later step failed")

func (s failAfter) RecordChanged(ctx context.Context, tx pgx.Tx, ev pipeline.Event) error {
	if err := s.Sink.RecordChanged(ctx, tx, ev); err != nil {
		return err
	}
	return errLater
}

func TestP1903_WriteThatFailsAfterTheSinkLeavesNothing(t *testing.T) {
	e := migrated(t)
	f := seedDueTenant(t, e)
	d, _ := publishDue(t, e, f, "P0D", "")
	r := mustCreate(t, e, newPipeline(e, dueSink(dueNow())), f, map[string]any{"title": "a"})

	bad := newPipeline(e, failAfter{dueSink(dueNow())})
	if _, err := write(context.Background(), e, bad, f.id, updateCmd(f, r.RecordID, r.Version, map[string]any{"end_date": dueToday})); !errors.Is(err, errLater) {
		t.Fatalf("write: %v, want the later failure", err)
	}
	if _, err := write(context.Background(), e, bad, f.id, createCmd(f, map[string]any{"title": "b", "end_date": dueToday})); !errors.Is(err, errLater) {
		t.Fatalf("create: %v, want the later failure", err)
	}
	for _, q := range []string{
		`SELECT count(*) FROM date_trigger_fired WHERE tenant_id = $1`,
		`SELECT count(*) FROM cascade_start WHERE tenant_id = $1`,
		`SELECT count(*) FROM outbox WHERE tenant_id = $1`,
	} {
		if n := count(t, e.super, q, f.id); n != 0 {
			t.Errorf("%s = %d, want 0", q, n)
		}
	}
	_ = d
}

// One write that fires a record trigger and a date trigger starts both, in
// definition_id order, so two writes claim in one order.
func TestP1903_RecordAndDateTriggersStartInDefinitionOrder(t *testing.T) {
	e := migrated(t)
	f := seedDueTenant(t, e)
	p := newPipeline(e, dueSink(dueNow()))
	type pub struct{ def, version uuid.UUID }
	var pubs []pub
	for range 3 {
		d, v := publishRecord(t, e, f, "record.created", "")
		pubs = append(pubs, pub{d, v})
		d, v = publishDue(t, e, f, "P0D", "")
		pubs = append(pubs, pub{d, v})
	}
	slices.SortFunc(pubs, func(a, b pub) int { return strings.Compare(a.def.String(), b.def.String()) })

	mustCreate(t, e, p, f, map[string]any{"title": "a", "end_date": dueToday})
	rows := interpRows(t, e, f.id, outbox.InterpreterKind) // by outbox id: UUIDv7, claim order
	if len(rows) != len(pubs) {
		t.Fatalf("%d starts, want %d", len(rows), len(pubs))
	}
	for i, r := range rows {
		if r.payload["definition_version_id"] != pubs[i].version.String() {
			t.Errorf("start %d is version %s, want %s (definition_id order)", i, r.payload["definition_version_id"], pubs[i].version)
		}
	}
}

// A stored trigger the code can't read fails the write, and nothing of it is
// stored.
func TestP1903_UnreadableStoredTriggerFailsTheWrite(t *testing.T) {
	for _, tc := range []struct{ name, on, trigger string }{
		{"bad when", "record.updated", `{"on": "record.updated", "entity": "incident", "when": {}}`},
		{"bad offset", "date.due", dueTrigger("P1M", "")},
		{"date.due with no field", "date.due", `{"on": "date.due", "entity": "incident", "offset": "P0D"}`},
		{"not an object", "record.updated", `"status == open"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := migrated(t)
			f := seedDueTenant(t, e)
			p := newPipeline(e, dueSink(dueNow()))
			r := mustCreate(t, e, p, f, map[string]any{"title": "a"})
			publishBody(t, e, workflowDefinition(t, e, f), tc.on, tc.trigger, f)
			auditBefore := recordEntries(t, e, r.RecordID)

			_, err := write(context.Background(), e, p, f.id, updateCmd(f, r.RecordID, r.Version, map[string]any{"end_date": dueToday}))
			if err == nil {
				t.Fatal("the write committed under an unreadable trigger")
			}
			if _, _, _, v, _ := storedData(t, e, r.RecordID); v != r.Version {
				t.Errorf("version %d, want %d: the write was stored", v, r.Version)
			}
			if n := recordEntries(t, e, r.RecordID); n != auditBefore {
				t.Errorf("%d audit entries, want %d", n, auditBefore)
			}
			if n := count(t, e.super, `SELECT count(*) FROM date_trigger_fired WHERE tenant_id = $1`, f.id) +
				count(t, e.super, `SELECT count(*) FROM outbox WHERE tenant_id = $1`, f.id); n != 0 {
				t.Errorf("%d fired or outbox rows, want 0", n)
			}
		})
	}
}

// Two tenants with the same definition id and date: a write in A starts only
// A's, and writes only A's fired row (CI-10).
func TestP1903_TwoTenantsStartOnlyTheWritersDefinition(t *testing.T) {
	e := migrated(t)
	a, b := seedDueTenant(t, e), seedDueTenant(t, e)
	def := workflowDefinition(t, e, a, b)
	vs := publishBody(t, e, def, "date.due", dueTrigger("P0D", ""), a, b)
	p := newPipeline(e, dueSink(dueNow()))

	r := mustCreate(t, e, p, a, map[string]any{"title": "a", "end_date": dueToday})
	if n := len(startsOf(t, e, a.id, vs[0])); n != 1 {
		t.Errorf("%d starts in A, want 1", n)
	}
	if n := count(t, e.super, `SELECT count(*) FROM outbox WHERE tenant_id = $1`, b.id); n != 0 {
		t.Errorf("%d outbox rows in B, want 0", n)
	}
	if n := count(t, e.super, `SELECT count(*) FROM date_trigger_fired WHERE tenant_id = $1`, b.id); n != 0 {
		t.Errorf("%d fired rows in B, want 0", n)
	}
	if got := fired(t, e, a.id, r.RecordID, def); !slices.Equal(got, []string{dueToday + " started"}) {
		t.Errorf("fired in A %q", got)
	}
}

// Today is the tenant's date: one minute either side of local midnight in
// Asia/Kolkata (UTC+5:30) and America/Los_Angeles (PDT, UTC-7).
func TestP1903_TodayIsTheTenantsDate(t *testing.T) {
	e := migrated(t)
	for _, tc := range []struct {
		zone     string
		midnight time.Time // local midnight starting 2027-04-01
	}{
		{"Asia/Kolkata", time.Date(2027, 3, 31, 18, 30, 0, 0, time.UTC)},
		{"America/Los_Angeles", time.Date(2027, 4, 1, 7, 0, 0, 0, time.UTC)},
	} {
		t.Run(tc.zone, func(t *testing.T) {
			f := seedDueTenant(t, e)
			mustExec(t, e.super, `UPDATE tenants SET time_zone = $2 WHERE id = $1`, f.id, tc.zone)
			d, _ := publishDue(t, e, f, "P0D", "")
			before := mustCreate(t, e, newPipeline(e, dueSink(tc.midnight.Add(-time.Minute))), f, map[string]any{"title": "a", "end_date": notDue})
			after := mustCreate(t, e, newPipeline(e, dueSink(tc.midnight.Add(time.Minute))), f, map[string]any{"title": "b", "end_date": notDue})
			if got := fired(t, e, f.id, before.RecordID, d); len(got) != 0 {
				t.Errorf("a minute before local midnight: fired %q, want none", got)
			}
			if got := fired(t, e, f.id, after.RecordID, d); !slices.Equal(got, []string{notDue + " started"}) {
				t.Errorf("a minute after local midnight: fired %q, want started", got)
			}
		})
	}

	// An unknown zone fails the write.
	f := seedDueTenant(t, e)
	mustExec(t, e.super, `UPDATE tenants SET time_zone = 'Nowhere/Atlantis' WHERE id = $1`, f.id)
	publishDue(t, e, f, "P0D", "")
	if _, err := write(context.Background(), e, newPipeline(e, dueSink(dueNow())), f.id,
		createCmd(f, map[string]any{"title": "a", "end_date": dueToday})); err == nil {
		t.Error("a create under an unknown time zone committed")
	}
}

// valuesSpy counts the calls of Event.Values the real sink makes.
type valuesSpy struct {
	eventsink.Sink
	n *atomic.Int64
}

func (s valuesSpy) RecordChanged(ctx context.Context, tx pgx.Tx, ev pipeline.Event) error {
	inner := ev.Values
	ev.Values = func() (map[string]any, map[string]any, error) {
		s.n.Add(1)
		return inner()
	}
	return s.Sink.RecordChanged(ctx, tx, ev)
}

// A type with no trigger, or only record triggers with no when, never asks
// for the values: such a write pays nothing for them.
func TestP1903_NoTriggerWhenNeverReadsValues(t *testing.T) {
	e := migrated(t)
	f := seedDueTenant(t, e)
	var n atomic.Int64
	p := newPipeline(e, valuesSpy{dueSink(dueNow()), &n})

	r := mustCreate(t, e, p, f, map[string]any{"title": "a", "end_date": dueToday})
	dueUpdate(t, e, p, f, &r, map[string]any{"end_date": dueBefore})
	publishRecord(t, e, f, "record.updated", "")
	publishRecord(t, e, f, "record.created", "")
	mustCreate(t, e, p, f, map[string]any{"title": "b"})
	dueUpdate(t, e, p, f, &r, map[string]any{"title": "c"})
	if got := n.Load(); got != 0 {
		t.Errorf("Values called %d times, want 0", got)
	}
	publishDue(t, e, f, "P0D", "")
	dueUpdate(t, e, p, f, &r, map[string]any{"title": "d"})
	if got := n.Load(); got != 1 {
		t.Errorf("Values called %d times once a date trigger exists, want 1 (computed once per write)", got)
	}
}

// switchOff switches a definition off, with the audit entry the commit check
// wants.
func switchOff(t *testing.T, e env, def uuid.UUID) {
	t.Helper()
	mustExec(t, e.super, `WITH r AS (UPDATE workflow_definitions SET enabled = false, switched_off_at = now() WHERE id = $1 RETURNING tenant_id, id)
		INSERT INTO audit_log (tenant_id, id, domain, action, subject_type, subject_id, actor_system, source, content_sha256)
		SELECT tenant_id, gen_random_uuid(), 'config', 'disable', 'workflow_definition', id, 'system', 'system', sha256(''::bytea) FROM r`, def)
}

// TICK-1883 (ADR-024 D5): a workflow that is switched off starts nothing from
// a create, a change or a date that is already due when it is saved; one that
// is on beside it still starts.
func TestTICK1883_SwitchedOffStartsNothingFromASave(t *testing.T) {
	e := migrated(t)
	f := seedDueTenant(t, e)
	p := newPipeline(e, dueSink(dueNow()))
	offCreate, vCreate := publishRecord(t, e, f, "record.created", "")
	offUpdate, vUpdate := publishRecord(t, e, f, "record.updated", "")
	offDue, vDue := publishDue(t, e, f, "P0D", "")
	for _, d := range []uuid.UUID{offCreate, offUpdate, offDue} {
		switchOff(t, e, d)
	}
	triggered := func() (ok bool) {
		if err := e.super.QueryRow(t.Context(), `SELECT `+eventsink.Sink{}.CreateTriggeredSQL()+` FROM entity_definitions e WHERE e.tenant_id = $1 AND e.key = $2`,
			f.id, entityKey).Scan(&ok); err != nil {
			t.Fatal(err)
		}
		return ok
	}
	if triggered() {
		t.Error("the create's prefetch finds a trigger, and every workflow is off")
	}
	r := mustCreate(t, e, p, f, map[string]any{"title": "a", "end_date": dueBefore})
	dueUpdate(t, e, p, f, &r, map[string]any{"title": "b"})
	for name, v := range map[string]uuid.UUID{"record.created": vCreate, "record.updated": vUpdate, "date.due": vDue} {
		if n := len(startsOf(t, e, f.id, v)); n != 0 {
			t.Errorf("%s: %d starts while off, want 0", name, n)
		}
	}
	if got := fired(t, e, f.id, r.RecordID, offDue); len(got) != 0 {
		t.Errorf("fired %q while off, want none, so that a sweep can still start it", got)
	}

	_, on := publishRecord(t, e, f, "record.created", "")
	if !triggered() {
		t.Error("the create's prefetch misses the workflow that is on")
	}
	mustCreate(t, e, p, f, map[string]any{"title": "c", "end_date": dueBefore})
	if n := len(startsOf(t, e, f.id, on)); n != 1 {
		t.Errorf("%d starts of the workflow that is on, want 1", n)
	}
	if n := len(startsOf(t, e, f.id, vCreate)) + len(startsOf(t, e, f.id, vDue)); n != 0 {
		t.Errorf("%d starts of the workflows that are off, want 0", n)
	}
}
