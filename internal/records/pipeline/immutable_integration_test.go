//go:build integration

package pipeline_test

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/entitytypes"
	"github.com/Navaladi2019/TicketingSystem/internal/outbox"
	"github.com/Navaladi2019/TicketingSystem/internal/records/pipeline"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/interp"
)

// P6-13 (ADR-005 §3.4 rule 2, Sec C7): x-nava-immutable through the real
// pipeline, as nava_app under RLS.

// withProps is schemaV1 with extra top-level property schemas appended.
func withProps(extra string) string {
	return strings.Replace(schemaV1, `"summary": {"type": "string"}`, `"summary": {"type": "string"}, `+extra, 1)
}

// immutableProps are the property schemas of immutableSchema.
const immutableProps = `"branch": {"type": "string", "x-nava-immutable": true},
    "site": {"type": "string", "x-nava-immutable": true}`

// immutableSchema is schemaV1 with branch and site marked immutable.
func immutableSchema() string { return withProps(immutableProps) }

// publish publishes schema as f's next version of the incident type.
func publish(t *testing.T, e env, f tenantFixture, schema string) {
	t.Helper()
	inTx(t, e, f.id, func(tx pgx.Tx) error {
		_, err := entitytypes.Store{}.Publish(context.Background(), tx, f.id, entitytypes.PublishInput{
			Key: entityKey, PublishedBy: f.principal.PrincipalID, Definition: definition(schema),
		})
		return err
	})
}

// snapshot is what a refused write must leave unchanged.
type snapshot struct {
	data             map[string]any
	version          int64
	schemaVersion    int
	audit, outboxRow int
	sinkCalls        int
}

func snap(t *testing.T, e env, f tenantFixture, sink *countingSink, id uuid.UUID) snapshot {
	t.Helper()
	var s snapshot
	s.data, _, _, s.version, s.schemaVersion = storedData(t, e, id)
	s.audit = count(t, e.super, "SELECT count(*) FROM audit_log WHERE tenant_id = $1", f.id)
	s.outboxRow = count(t, e.super, "SELECT count(*) FROM outbox WHERE tenant_id = $1", f.id)
	s.sinkCalls = sink.calls()
	return s
}

// wantImmutable asserts err is the P6-13 refusal naming fields, wrapped in
// ErrAtVersion, and that the record, audit_log, outbox and sink are as before.
func wantImmutable(t *testing.T, e env, f tenantFixture, sink *countingSink, id uuid.UUID, before snapshot, err error, fields ...string) {
	t.Helper()
	var fi *pipeline.ErrFieldImmutable
	var av *pipeline.ErrAtVersion
	if !errors.As(err, &fi) || !errors.As(err, &av) || pipeline.ErrorCode(err) != pipeline.CodeFieldImmutable {
		t.Fatalf("err = %v (code %q), want *ErrFieldImmutable in *ErrAtVersion, field_immutable", err, pipeline.ErrorCode(err))
	}
	if !slices.Equal(fi.Fields, fields) {
		t.Errorf("fields = %q, want %q", fi.Fields, fields)
	}
	if after := snap(t, e, f, sink, id); !reflect.DeepEqual(after, before) {
		t.Errorf("after the refusal = %+v, want unchanged %+v", after, before)
	}
}

// Every update path refuses a change to a stored immutable value: a user, a
// system source and a workflow source; removing it with a merge-patch null;
// two failing properties are both named, sorted. The same value is accepted.
func TestImmutableRefusedOnEveryUpdatePath(t *testing.T) {
	e := migrated(t)
	f := seedTenantWith(t, e, definition(immutableSchema()))
	sink := &countingSink{}
	p := newPipeline(e, sink)
	ctx := context.Background()
	rec := mustCreate(t, e, p, f, map[string]any{"title": "t", "branch": "b1", "site": "s1"})

	system := func(patch map[string]any) pipeline.Command {
		c := updateCmd(f, rec.RecordID, 1, patch)
		c.Actor, c.Source = f.system(), pipeline.SourceSystem
		return c
	}
	workflow := func(patch map[string]any) pipeline.Command {
		c := updateCmd(f, rec.RecordID, 1, patch)
		c.Source, c.Causation = pipeline.SourceWorkflow, workflowCausation()
		return c
	}
	tests := []struct {
		name   string
		cmd    pipeline.Command
		fields []string
	}{
		{"user changes", updateCmd(f, rec.RecordID, 1, map[string]any{"branch": "b2"}), []string{"/branch"}},
		{"system source changes", system(map[string]any{"branch": "b2"}), []string{"/branch"}},
		{"workflow source changes", workflow(map[string]any{"site": "s2"}), []string{"/site"}},
		{"merge-patch null removes", updateCmd(f, rec.RecordID, 1, map[string]any{"branch": nil}), []string{"/branch"}},
		{"two properties, sorted", updateCmd(f, rec.RecordID, 1, map[string]any{"site": "s2", "branch": "b2", "summary": "x"}),
			[]string{"/branch", "/site"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			before := snap(t, e, f, sink, rec.RecordID)
			_, err := write(ctx, e, p, f.id, tt.cmd)
			wantImmutable(t, e, f, sink, rec.RecordID, before, err, tt.fields...)
		})
	}

	// The same value, sent along with another change, is accepted.
	if _, err := write(ctx, e, p, f.id, updateCmd(f, rec.RecordID, 1, map[string]any{"branch": "b1", "site": "s1", "summary": "ok"})); err != nil {
		t.Fatalf("patch with the same immutable values: %v", err)
	}
	if data, _, _, version, _ := storedData(t, e, rec.RecordID); data["summary"] != "ok" || data["branch"] != "b1" || version != 2 {
		t.Errorf("stored = %v at version %d, want summary ok, branch b1, version 2", data, version)
	}
}

// Set-once: a record created without the property may get it once by PATCH;
// after that it is refused. A record stored with null may get a value.
func TestImmutableFillFromAbsentOnce(t *testing.T) {
	e := migrated(t)
	f := seedTenantWith(t, e, definition(immutableSchema()))
	sink := &countingSink{}
	p := newPipeline(e, sink)
	ctx := context.Background()

	rec := mustCreate(t, e, p, f, map[string]any{"title": "t"})
	if _, err := write(ctx, e, p, f.id, updateCmd(f, rec.RecordID, 1, map[string]any{"branch": "b1"})); err != nil {
		t.Fatalf("fill from absent: %v", err)
	}
	before := snap(t, e, f, sink, rec.RecordID)
	_, err := write(ctx, e, p, f.id, updateCmd(f, rec.RecordID, 2, map[string]any{"branch": "b2"}))
	wantImmutable(t, e, f, sink, rec.RecordID, before, err, "/branch")

	// A null stored value counts as absent. The schema types site as a
	// string, so the null is planted as the superuser.
	corrupt(t, e, f, rec.RecordID, `UPDATE records SET data = jsonb_set(data, '{site}', 'null'), version = version + 1 WHERE id = $1 RETURNING version`)
	if _, err := write(ctx, e, p, f.id, updateCmd(f, rec.RecordID, 3, map[string]any{"site": "s1"})); err != nil {
		t.Fatalf("fill from null: %v", err)
	}
}

// A record stored at schema version N is checked under version N+1, which
// adds the keyword (decision 3: the definition the write runs under).
func TestImmutableAddedByLaterVersion(t *testing.T) {
	e := migrated(t)
	plain := withProps(`"branch": {"type": "string"}`)
	f := seedTenantWith(t, e, definition(plain))
	sink := &countingSink{}
	p := newPipeline(e, sink)
	ctx := context.Background()

	held := mustCreate(t, e, p, f, map[string]any{"title": "t", "branch": "b1"})
	empty := mustCreate(t, e, p, f, map[string]any{"title": "u"})
	publish(t, e, f, withProps(`"branch": {"type": "string", "x-nava-immutable": true}`))
	if _, _, _, _, sv := storedData(t, e, held.RecordID); sv != 1 {
		t.Fatalf("schema_version = %d, want the record still at 1", sv)
	}

	before := snap(t, e, f, sink, held.RecordID)
	_, err := write(ctx, e, p, f.id, updateCmd(f, held.RecordID, 1, map[string]any{"branch": "b2"}))
	wantImmutable(t, e, f, sink, held.RecordID, before, err, "/branch")
	var av *pipeline.ErrAtVersion
	if errors.As(err, &av) && av.SchemaVersion != 2 {
		t.Errorf("ErrAtVersion.SchemaVersion = %d, want 2", av.SchemaVersion)
	}
	// A record of version 1 that lacks the property gets it once.
	if _, err := write(ctx, e, p, f.id, updateCmd(f, empty.RecordID, 1, map[string]any{"branch": "b9"})); err != nil {
		t.Fatalf("fill from absent under v2: %v", err)
	}
}

// OpMaterialize fills a new immutable property's default into a record that
// lacks it (set-once covers the schema backfill); afterwards a PATCH may not
// change the filled value.
func TestImmutableMaterializeFillsFromAbsent(t *testing.T) {
	e := migrated(t)
	f := seedTenant(t, e)
	sink := &countingSink{}
	p := newPipeline(e, sink)
	ctx := context.Background()

	rec := mustCreate(t, e, p, f, map[string]any{"title": "t"})
	publish(t, e, f, withProps(`"site": {"type": "string", "default": "hq", "x-nava-immutable": true}`))
	got, err := write(ctx, e, p, f.id, materializeAt(f, rec.RecordID, outbox.Causation{}))
	if err != nil || !got.Written {
		t.Fatalf("materialize = %+v, %v; want written", got, err)
	}
	if data, _, _, _, _ := storedData(t, e, rec.RecordID); data["site"] != "hq" {
		t.Fatalf("site = %v, want the default hq", data["site"])
	}
	before := snap(t, e, f, sink, rec.RecordID)
	_, err = write(ctx, e, p, f.id, updateCmd(f, rec.RecordID, 2, map[string]any{"site": "branch-office"}))
	wantImmutable(t, e, f, sink, rec.RecordID, before, err, "/site")
}

// A nava_worker workflow write that changes an immutable value ends as the
// port's validation rejection, which the interpreter never retries, and
// writes nothing (decision 6).
func TestWorkflowWriter_ImmutableIsValidationRejection(t *testing.T) {
	e := migrated(t)
	f := seedTenantWith(t, e, definition(immutableSchema()))
	w := newWorker(t, e)
	sink := &countingSink{}
	r := mustCreate(t, e, newPipeline(e, nil), f, map[string]any{"title": "printer", "branch": "b1"})
	run, _ := openRun(t, e, f, r.RecordID, false)
	cause := seedCauseRow(t, e, f.id, run, uuid.New(), 0, time.Now())
	before := snap(t, e, f, sink, r.RecordID)

	err := asRun(t, f.id, run, func(ctx context.Context) error {
		return w.writer.Write(ctx, f.id, r.RecordID, uuid.New(), cause, "k-immutable", map[string]any{"branch": "b2"})
	})
	if !errors.Is(err, interp.ErrValidation) {
		t.Fatalf("Write = %v, want interp.ErrValidation", err)
	}
	if after := snap(t, e, f, sink, r.RecordID); !reflect.DeepEqual(after, before) {
		t.Errorf("after the refusal = %+v, want unchanged %+v", after, before)
	}
}
