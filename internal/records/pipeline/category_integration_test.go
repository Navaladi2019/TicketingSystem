//go:build integration

package pipeline_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/authz/acltest"
	"github.com/Navaladi2019/TicketingSystem/internal/entitytypes"
	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
	"github.com/Navaladi2019/TicketingSystem/internal/outbox"
	"github.com/Navaladi2019/TicketingSystem/internal/records/pipeline"
	"github.com/Navaladi2019/TicketingSystem/internal/records/store"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/interp"
)

// TICK-1464 (ADR-015 D4, D5, D8) for the writes no route makes: the workflow
// writer, a system write, the schema backfill, and the statements each sends.

// catDef is the incident type with categories. extra are more of hardware's
// required fields; shared more shared properties, each ending in a comma.
func catDef(extra, shared string) metadata.Definition {
	d := definition(strings.Replace(schemaV1, `"properties": {`,
		`"properties": {`+shared+`"category": {"type": "string", "enum": ["hardware", "software"]},`, 1))
	d.Categories = json.RawMessage(`{"format":1,"field":"category","items":{
	  "hardware":{"properties":{"device_model":{"type":"string"},"serial":{"type":"string"}},"required":["device_model"` + extra + `]},
	  "software":{"properties":{"release":{"type":"integer"}}}}}`)
	return d
}

func publishDef(t *testing.T, e env, f tenantFixture, d metadata.Definition) {
	t.Helper()
	inTx(t, e, f.id, func(tx pgx.Tx) error {
		_, err := entitytypes.Store{}.Publish(context.Background(), tx, f.id, entitytypes.PublishInput{Key: entityKey, PublishedBy: f.principal.PrincipalID, Definition: d})
		return err
	})
}

// dormant is the record's dormant_data as PostgreSQL prints it.
func dormant(t *testing.T, e env, id uuid.UUID) string {
	t.Helper()
	var s string
	if err := e.super.QueryRow(context.Background(), `SELECT coalesce(dormant_data::text, 'NULL') FROM records WHERE id = $1`, id).Scan(&s); err != nil {
		t.Fatal(err)
	}
	return s
}

const asideX1 = `{"hardware": {"device_model": "X1"}}`

// mustUpdate is an update by f's principal at version.
func mustUpdate(t *testing.T, e env, p *pipeline.Pipeline, f tenantFixture, id uuid.UUID, version int64, patch map[string]any) {
	t.Helper()
	if _, err := write(context.Background(), e, p, f.id, updateCmd(f, id, version, patch)); err != nil {
		t.Fatalf("update %v: %v", patch, err)
	}
}

// The workflow writer, as the real nava_worker: a step that sets another
// category's field fails; a step on an old record that lacks a required field
// works; a step that changes the category makes the same moves, once.
func TestWorkflowStepAndCategories(t *testing.T) {
	e := migrated(t)
	f := seedTenantWith(t, e, catDef("", ""))
	w := newWorker(t, e)
	p := newPipeline(e, nil)
	r := mustCreate(t, e, p, f, map[string]any{"title": "t", "category": "hardware", "device_model": "X1"})
	run, _ := openRun(t, e, f, r.RecordID, false)
	cause := seedCauseRow(t, e, f.id, run, uuid.New(), 0, time.Now())
	step := func(key string, set map[string]any) error {
		return asRun(t, f.id, run, func(ctx context.Context) error {
			return w.writer.Write(ctx, f.id, r.RecordID, uuid.New(), cause, key, set)
		})
	}

	if err := step("foreign", map[string]any{"release": 1}); !errors.Is(err, interp.ErrValidation) {
		t.Errorf("another category's field: %v, want ErrValidation", err)
	}
	if v := versionOf(t, e, r.RecordID); v != 1 {
		t.Fatalf("version %d after a refused step, want 1", v)
	}
	publishDef(t, e, f, catDef(`, "serial"`, ""))
	if err := step("old record", map[string]any{"summary": "s"}); err != nil {
		t.Errorf("a step on a record that lacks a required field: %v", err)
	}
	for range 2 {
		if err := step("change", map[string]any{"category": "software"}); err != nil {
			t.Fatalf("a step that changes the category: %v", err)
		}
	}
	if got, v := dormant(t, e, r.RecordID), versionOf(t, e, r.RecordID); got != asideX1 || v != 3 {
		t.Errorf("dormant_data %s at version %d, want %s at 3", got, v, asideX1)
	}
	if err := step("back", map[string]any{"category": "hardware"}); !errors.Is(err, interp.ErrValidation) {
		t.Errorf("a step into a category with a required field missing: %v, want ErrValidation", err)
	}
}

// A system write has no user, so D8 does not apply to it; D4 does.
func TestSystemWriteSkipsTheHiddenFieldRule(t *testing.T) {
	e := migrated(t)
	f := seedTenantWith(t, e, catDef(`, "serial"`, ""))
	p := newPipeline(e, nil)
	ctx := context.Background()
	with := mustCreate(t, e, p, f, map[string]any{"title": "t", "category": "hardware", "device_model": "X1", "serial": "S1"}).RecordID
	without := mustCreate(t, e, p, f, map[string]any{"title": "t"}).RecordID
	mustUpdate(t, e, p, f, with, 1, map[string]any{"category": "software"})
	inTx(t, e, f.id, func(tx pgx.Tx) error {
		_, err := acltest.PublishPolicy(ctx, tx, entityKey, []authz.Rule{acltest.AllowUsers(f.principal.PrincipalID)}, []authz.Mask{{Field: "serial"}})
		return err
	})
	hardware := func(id uuid.UUID, version int64, source pipeline.Source) error {
		cmd := updateCmd(f, id, version, map[string]any{"category": "hardware"})
		if id == without {
			cmd.Data["device_model"] = "X2"
		}
		cmd.Source = source
		if source == pipeline.SourceSystem {
			cmd.Actor = f.system()
		}
		_, err := write(ctx, e, p, f.id, cmd)
		return err
	}
	missing := metadata.FieldError{Path: "/serial", Code: "required"}
	wantFields(t, hardware(with, 2, pipeline.SourceUser), missing)
	wantFields(t, hardware(without, 1, pipeline.SourceSystem), missing)
	if err := hardware(with, 2, pipeline.SourceSystem); err != nil {
		t.Errorf("system, value set aside: %v", err)
	}
	if got := dormant(t, e, with); got != "NULL" {
		t.Errorf("dormant_data = %s, want NULL", got)
	}
}

// The backfill never touches dormant_data, and works on a record that lacks a
// required field or sits in a retired category.
func TestBackfillLeavesSetAsideValues(t *testing.T) {
	e := migrated(t)
	f := seedTenantWith(t, e, catDef("", ""))
	p := newPipeline(e, nil)
	ctx := context.Background()
	left := mustCreate(t, e, p, f, map[string]any{"title": "t", "category": "hardware", "device_model": "X1"}).RecordID
	in := mustCreate(t, e, p, f, map[string]any{"title": "t", "category": "hardware", "device_model": "X1"}).RecordID
	mustUpdate(t, e, p, f, left, 1, map[string]any{"category": "software"})
	d := catDef(`, "serial"`, `"channel": {"type": "string", "default": "email"},`)
	d.Categories = json.RawMessage(strings.Replace(string(d.Categories), `"hardware":{`, `"hardware":{"retired":true,`, 1))
	publishDef(t, e, f, d)
	for _, id := range []uuid.UUID{left, in} {
		if got, err := write(ctx, e, p, f.id, materializeAt(f, id, outbox.Causation{})); err != nil || !got.Written {
			t.Errorf("materialize = %+v, %v", got, err)
		}
	}
	if got := dormant(t, e, left); got != asideX1 {
		t.Errorf("dormant_data = %s, want it byte-identical: %s", got, asideX1)
	}
}

// sqlTracer records every statement a pool sends.
type sqlTracer struct {
	mu  sync.Mutex
	sql []string
}

func (s *sqlTracer) add(sql string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sql = append(s.sql, sql)
}

func (s *sqlTracer) TraceQueryStart(ctx context.Context, _ *pgx.Conn, d pgx.TraceQueryStartData) context.Context {
	s.add(d.SQL)
	return ctx
}
func (*sqlTracer) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}
func (s *sqlTracer) TraceBatchStart(ctx context.Context, _ *pgx.Conn, d pgx.TraceBatchStartData) context.Context {
	for _, q := range d.Batch.QueuedQueries {
		s.add(q.SQL)
	}
	return ctx
}
func (*sqlTracer) TraceBatchQuery(context.Context, *pgx.Conn, pgx.TraceBatchQueryData) {}
func (*sqlTracer) TraceBatchEnd(context.Context, *pgx.Conn, pgx.TraceBatchEndData)     {}

// Only a category change reads or writes dormant_data. Every other save, with
// categories or without, sends one and the same list of statements.
func TestOnlyACategoryChangeSendsDormantData(t *testing.T) {
	e := migrated(t)
	tr := &sqlTracer{}
	cfg := serverPoolConfig(t, appDSN(t, e.platform))
	cfg.ConnConfig.Tracer = tr
	traced := e
	traced.app = newPool(t, cfg)
	p := newPipeline(e, nil)

	statements := func(f tenantFixture, id uuid.UUID, version int64, patch map[string]any) string {
		t.Helper()
		tr.sql = nil
		mustUpdate(t, traced, p, f, id, version, patch)
		return strings.ReplaceAll(strings.Join(tr.sql, "\n"), f.id.String(), "<tenant>")
	}
	plain := seedTenant(t, e)
	a := mustCreate(t, e, p, plain, map[string]any{"title": "t"}).RecordID
	want := statements(plain, a, 1, map[string]any{"summary": "s"})
	if strings.Contains(want, "dormant_data") || strings.Contains(want, "FOR NO KEY UPDATE") {
		t.Errorf("a type without categories: %s", want)
	}
	cats := seedTenantWith(t, e, catDef("", ""))
	b := mustCreate(t, e, p, cats, map[string]any{"title": "t", "category": "hardware", "device_model": "X1"}).RecordID
	if got := statements(cats, b, 1, map[string]any{"device_model": "X2", "category": "hardware"}); got != want {
		t.Errorf("an ordinary save sends\n%s\nwant\n%s", got, want)
	}
	got := statements(cats, b, 2, map[string]any{"category": "software"})
	if strings.Contains(got, "FOR NO KEY UPDATE") || strings.Contains(got, "FOR UPDATE") {
		t.Errorf("a category change takes no row lock of its own: %s", got)
	}
	if read, update := strings.Index(got, "SELECT dormant_data FROM records"), strings.Index(got, "dormant_data = "); read < 0 || update < read {
		t.Errorf("a category change reads, then writes dormant_data: %s", got)
	}
}

// Two category changes from one version, no row lock of ours: the second reads
// at version 1, waits in its UPDATE on the first's row, then is
// ErrVersionConflict (a 412, never a deadlock), and nothing set aside is lost.
func TestConcurrentCategoryChanges(t *testing.T) {
	e := migrated(t)
	f := seedTenantWith(t, e, catDef("", ""))
	p := newPipeline(e, nil)
	ctx := context.Background()
	id := mustCreate(t, e, p, f, map[string]any{"title": "t", "category": "hardware", "device_model": "X1"}).RecordID

	wrote, release, first := make(chan error, 1), make(chan struct{}), make(chan error, 1)
	go func() {
		first <- tenancy.InTenantTx(ctx, e.app, f.id, func(tx pgx.Tx) error {
			_, err := p.Write(ctx, tx, updateCmd(f, id, 1, map[string]any{"category": "software"}))
			wrote <- err
			<-release
			return err
		})
	}()
	if err := <-wrote; err != nil {
		close(release)
		t.Fatalf("first change: %v", err)
	}
	second := make(chan error, 1)
	go func() {
		_, err := write(ctx, e, p, f.id, updateCmd(f, id, 1, map[string]any{"category": nil}))
		second <- err
	}()
	waitForLockWait(t, e)
	close(release)
	if err := <-first; err != nil {
		t.Fatalf("first commit: %v", err)
	}
	if err := <-second; !errors.Is(err, pipeline.ErrVersionConflict) {
		t.Errorf("second change: %v, want ErrVersionConflict", err)
	}
	if got, v := dormant(t, e, id), versionOf(t, e, id); got != asideX1 || v != 2 {
		t.Errorf("dormant_data %s at version %d, want %s at 2", got, v, asideX1)
	}
}

// TICK-1465 step 8: two overlapping saves of one record from one version, both
// category changes and both setting the same unique value. With no row lock of
// ours the second waits in its UPDATE for the first, then is a version
// conflict (a 412), never a deadlock or a unique violation, and the value the
// first set aside is kept.
func TestOverlappingCategoryChangesSettingOneUniqueValue(t *testing.T) {
	e := migrated(t)
	f := seedTenantWith(t, e, catDef("", `"serial_no": {"type": "string", "x-nava-unique": true},`))
	p := newPipeline(e, nil)
	ctx := context.Background()
	id := mustCreate(t, e, p, f, map[string]any{"title": "t", "category": "hardware", "device_model": "X1"}).RecordID

	wrote, release, first := make(chan error, 1), make(chan struct{}), make(chan error, 1)
	go func() {
		first <- tenancy.InTenantTx(ctx, e.app, f.id, func(tx pgx.Tx) error {
			_, err := p.Write(ctx, tx, updateCmd(f, id, 1, map[string]any{"category": "software", "serial_no": "S1"}))
			wrote <- err
			<-release
			return err
		})
	}()
	if err := <-wrote; err != nil {
		close(release)
		t.Fatalf("first change: %v", err)
	}
	second := make(chan error, 1)
	go func() {
		_, err := write(ctx, e, p, f.id, updateCmd(f, id, 1, map[string]any{"category": nil, "serial_no": "S1"}))
		second <- err
	}()
	waitForLockWait(t, e)
	close(release)
	if err := <-first; err != nil {
		t.Fatalf("first commit: %v", err)
	}
	if err := <-second; !errors.Is(err, pipeline.ErrVersionConflict) {
		t.Errorf("second change: %v, want ErrVersionConflict", err)
	}
	if got, v := dormant(t, e, id), versionOf(t, e, id); got != asideX1 || v != 2 {
		t.Errorf("dormant_data %s at version %d, want %s at 2", got, v, asideX1)
	}
}

// TICK-1465 step 8, the lock order the old row lock deadlocked on. A category
// change used to take the row lock (LockDormant) and then the advisory lock of
// a unique value; a plain save takes the advisory lock first and the row in its
// UPDATE. Here tx B holds the advisory lock of "S1", save A (a category change
// setting S1) runs and waits for it, then B does a plain save of the same record
// and commits. With a row lock A would hold the row while B's UPDATE waits for
// it: PostgreSQL ends one of them with 40P01. Without it B saves and A is a
// version conflict.
func TestCategoryChangeAndPlainSaveInTheOtherLockOrder(t *testing.T) {
	e := migrated(t)
	f := seedTenantWith(t, e, catDef("", `"serial_no": {"type": "string", "x-nava-unique": true},`))
	p := newPipeline(e, nil)
	ctx := context.Background()
	id := mustCreate(t, e, p, f, map[string]any{"title": "t", "category": "hardware", "device_model": "X1"}).RecordID
	var defID uuid.UUID
	if err := e.super.QueryRow(ctx, `SELECT id FROM entity_definitions WHERE tenant_id = $1 AND key = $2`, f.id, entityKey).Scan(&defID); err != nil {
		t.Fatal(err)
	}
	canon, _ := pipeline.CanonicalValue("S1", false)
	asideBefore := dormant(t, e, id)

	a := make(chan error, 1)
	err := tenancy.InTenantTx(ctx, e.app, f.id, func(tx pgx.Tx) error {
		if err := store.LockUnique(ctx, tx, f.id, defID, "serial_no", canon); err != nil {
			return err
		}
		go func() {
			_, err := write(ctx, e, p, f.id, updateCmd(f, id, 1, map[string]any{"category": "software", "serial_no": "S1"}))
			a <- err
		}()
		waitForLockWait(t, e)
		_, err := p.Write(ctx, tx, updateCmd(f, id, 1, map[string]any{"serial_no": "S1"}))
		return err
	})
	if err != nil {
		t.Fatalf("plain save: %v (a 40P01 here is the old row lock)", err)
	}
	if err := <-a; !errors.Is(err, pipeline.ErrVersionConflict) {
		t.Errorf("category change: %v, want ErrVersionConflict", err)
	}
	if got, v := dormant(t, e, id), versionOf(t, e, id); got != asideBefore || v != 2 {
		t.Errorf("dormant_data %s at version %d, want %s at 2", got, v, asideBefore)
	}
}
