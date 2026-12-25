//go:build integration

// P19-04 (TICK-1577, ADR-019 D11, annex 2) against a real PostgreSQL,
// migrated with the real migrations: records are written through the real
// pipeline and EventSink as nava_app, and the sweep and the chain run as
// nava_worker (Book, Sweep) and nava_app (EnsureChain, Restart), under RLS.
// make test-integration sets NAVA_TEST_PG_URL to the shared cluster's
// superuser; the package drops and recreates the manifest's databases and
// roles there once per run, and each test works in tenants of its own.

package datesweep_test

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Navaladi2019/TicketingSystem/db"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/platform/platformtest"
	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/authz/acltest"
	"github.com/Navaladi2019/TicketingSystem/internal/datesweep"
	"github.com/Navaladi2019/TicketingSystem/internal/db/audited"
	"github.com/Navaladi2019/TicketingSystem/internal/db/catalog"
	"github.com/Navaladi2019/TicketingSystem/internal/db/migrate"
	"github.com/Navaladi2019/TicketingSystem/internal/db/roles"
	"github.com/Navaladi2019/TicketingSystem/internal/entitytypes"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
	"github.com/Navaladi2019/TicketingSystem/internal/outbox"
	"github.com/Navaladi2019/TicketingSystem/internal/records/pipeline"
	"github.com/Navaladi2019/TicketingSystem/internal/records/pipeline/eventsink"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/recordports"
)

const entityKey = "contract"

func testPassword(role string) (string, bool) { return "test-pw-" + role, true }

type itEnv struct {
	super  *pgx.Conn // the platform database as superuser: seeding and reading back
	app    *pgxpool.Pool
	worker *pgxpool.Pool
	purge  *pgxpool.Pool // nava_purge: the chain-dead gauge reads every tenant's head
	// appCfg and workerCfg are the two pools' configs, for a pool of the same
	// role with a fault injector (faults_integration_test.go).
	appCfg, workerCfg *pgxpool.Config
}

//nolint:gochecknoglobals // one migrated cluster per package run
var (
	envOnce sync.Once
	envErr  error
	shared  itEnv
)

func migrated(t *testing.T) itEnv {
	t.Helper()
	url := os.Getenv("NAVA_TEST_PG_URL")
	if url == "" {
		t.Fatal("NAVA_TEST_PG_URL is not set; run make test-integration")
	}
	envOnce.Do(func() { shared, envErr = setup(url) })
	if envErr != nil {
		t.Fatal(envErr)
	}
	return shared
}

func setup(url string) (itEnv, error) {
	ctx := context.Background()
	super, err := pgx.ParseConfig(url)
	if err != nil {
		return itEnv{}, err
	}
	m, am, err := audited.Load(db.Grants(), db.AuditedTables())
	if err != nil {
		return itEnv{}, err
	}
	conn, err := pgx.ConnectConfig(ctx, super)
	if err != nil {
		return itEnv{}, err
	}
	for _, d := range m.DatabaseNames() {
		if _, err := conn.Exec(ctx, "DROP DATABASE IF EXISTS "+pgx.Identifier{d}.Sanitize()+" WITH (FORCE)"); err != nil {
			return itEnv{}, err
		}
	}
	for _, r := range m.RoleNames() {
		if _, err := conn.Exec(ctx, "DROP ROLE IF EXISTS "+pgx.Identifier{r}.Sanitize()); err != nil {
			return itEnv{}, err
		}
	}
	_ = conn.Close(ctx)
	log := slog.New(slog.DiscardHandler)
	if _, err := roles.Run(ctx, super, m, testPassword, log); err != nil {
		return itEnv{}, err
	}
	g, err := catalog.ParseGlobalTables(db.GlobalTables())
	if err != nil {
		return itEnv{}, err
	}
	owner := super.Copy()
	owner.User = m.Owner()
	owner.Password, _ = testPassword(m.Owner())
	owner.Database = m.PlatformDatabase
	if _, err := migrate.Run(ctx, owner, db.Migrations(), m, am, g, log, migrate.Options{LockRetrySeconds: 1}); err != nil {
		return itEnv{}, err
	}
	platformSuper := super.Copy()
	platformSuper.Database = m.PlatformDatabase
	var e itEnv
	if e.super, err = pgx.ConnectConfig(ctx, platformSuper); err != nil {
		return itEnv{}, err
	}
	pool := func(role string, server bool) (*pgxpool.Pool, error) {
		cfg, err := pgxpool.ParseConfig("")
		if err != nil {
			return nil, err
		}
		cfg.ConnConfig = super.Copy()
		cfg.ConnConfig.User = role
		cfg.ConnConfig.Password, _ = testPassword(role)
		cfg.ConnConfig.Database = m.PlatformDatabase
		if server {
			// nava-core's protocol mode (cmd/nava-core): unnamed statements.
			cfg.ConnConfig.DefaultQueryExecMode = pgx.QueryExecModeExec
		}
		cfg.MaxConns = 8
		if server {
			e.appCfg = cfg.Copy()
		} else {
			e.workerCfg = cfg.Copy()
		}
		return pgxpool.NewWithConfig(ctx, cfg)
	}
	if e.app, err = pool("nava_app", true); err != nil {
		return itEnv{}, err
	}
	if e.worker, err = pool("nava_worker", false); err != nil {
		return itEnv{}, err
	}
	purgeCfg, err := pgxpool.ParseConfig("")
	if err != nil {
		return itEnv{}, err
	}
	purgeCfg.ConnConfig = super.Copy()
	purgeCfg.ConnConfig.User = "nava_purge"
	purgeCfg.ConnConfig.Password, _ = testPassword("nava_purge")
	purgeCfg.ConnConfig.Database = m.PlatformDatabase
	purgeCfg.ConnConfig.DefaultQueryExecMode = pgx.QueryExecModeExec
	purgeCfg.MaxConns = 2
	if e.purge, err = pgxpool.NewWithConfig(ctx, purgeCfg); err != nil {
		return itEnv{}, err
	}
	return e, nil
}

func mustExec(t *testing.T, conn *pgx.Conn, sql string, args ...any) {
	t.Helper()
	if _, err := conn.Exec(context.Background(), sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

func count(t *testing.T, conn *pgx.Conn, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := conn.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return n
}

// contractSchema is the contract type: end_date is a filterable date (the
// sweep's index, rfv_ts), tier has a default (for when).
const contractSchema = `{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "type": "object",
  "additionalProperties": false,
  "required": ["title"],
  "properties": {
    "title": {"type": "string", "minLength": 1},
    "status": {"type": "string", "enum": ["open", "closed"]},
    "tier": {"type": "string", "enum": ["basic", "gold"], "default": "basic"},
    "note": {"type": "string"},
    "end_date": {"type": "string", "format": "date", "x-nava-filterable": true}
  }
}`

func contractDefinition() metadata.Definition {
	return metadata.Definition{
		Key:          entityKey,
		Schema:       json.RawMessage(contractSchema),
		NumberPrefix: "CON",
		FixedColumns: map[string]string{"status": metadata.ColumnState},
		States: metadata.StateModel{
			Initial:     "open",
			States:      []string{"open", "closed"},
			Transitions: []metadata.Transition{{From: "open", To: "closed"}},
		},
	}
}

// tenantFx is one tenant with a principal and the contract type, its
// end_date index ready.
type tenantFx struct {
	id        uuid.UUID
	principal identity.Principal
	entity    uuid.UUID // the contract type's entity_definitions.id
	field     uuid.UUID // end_date's record_index_fields.id
}

// newTenant seeds a tenant in time zone zone.
func newTenant(t *testing.T, e itEnv, zone string) tenantFx {
	t.Helper()
	ctx := context.Background()
	f := tenantFx{id: uuid.New()}
	f.principal = identity.Principal{TenantID: f.id, PrincipalID: uuid.New(), Kind: identity.PrincipalKindUser}
	if _, err := platformtest.ExecTenant(ctx, e.super, platformtest.Create, f.id,
		"INSERT INTO tenants (id, state, time_zone) VALUES ($1, 'active', $2)", f.id, zone); err != nil {
		t.Fatal(err)
	}
	if err := acltest.TwoPersonOff(ctx, e.super, f.id); err != nil {
		t.Fatal(err)
	}
	mustExec(t, e.super, `INSERT INTO principals (tenant_id, id, keycloak_user_id, enabled, synced_at)
		VALUES ($1, $2, $3, true, now())`, f.id, f.principal.PrincipalID, "kc-"+f.principal.PrincipalID.String())
	if err := tenancy.InTenantTx(ctx, e.app, f.id, func(tx pgx.Tx) error {
		if _, err := (entitytypes.Store{}).Create(ctx, tx, f.id, entitytypes.NewInput{
			Name: entityKey, PublishedBy: f.principal.PrincipalID, Definition: contractDefinition(),
		}); err != nil {
			return err
		}
		_, err := acltest.Publish(ctx, tx, entityKey, acltest.AllowUsers(f.principal.PrincipalID))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := e.super.QueryRow(ctx, `SELECT d.id, f.id FROM entity_definitions d
		JOIN record_index_fields f ON f.tenant_id = d.tenant_id AND f.entity_definition_id = d.id AND f.field_key = 'end_date'
		WHERE d.tenant_id = $1 AND d.key = $2`, f.id, entityKey).Scan(&f.entity, &f.field); err != nil {
		t.Fatalf("the end_date index: %v", err)
	}
	// Create wrote the registry row as backfilling; mark it ready, as the
	// backfill of an empty type would.
	setIndex(t, e, f, "ready", "side")
	return f
}

func setIndex(t *testing.T, e itEnv, f tenantFx, state, storage string) {
	t.Helper()
	slot := any(nil)
	if storage == "slot" {
		slot = 5
	}
	mustExec(t, e.super, `UPDATE record_index_fields SET state = $3, storage = $4, slot = $5
		WHERE tenant_id = $1 AND id = $2`, f.id, f.field, state, storage, slot)
}

// earlyClock is the save path's clock in most tests: so long ago that no
// save fires a date trigger itself, and every start comes from the sweep.
func earlyClock() time.Time { return time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC) }

func newPipeline(e itEnv, now func() time.Time) *pipeline.Pipeline {
	return pipeline.New(authz.ACL{Policies: authz.PolicyStore{}, Definitions: entitytypes.Store{}}, entitytypes.Store{},
		eventsink.Sink{Now: now}, pipeline.PoolRunner{Pool: e.app, AllocTimeout: 5 * time.Second}, pipeline.SystemClock{})
}

// create writes a contract through the pipeline and returns its id.
func create(t *testing.T, e itEnv, f tenantFx, data map[string]any) uuid.UUID {
	t.Helper()
	if data["title"] == nil {
		data["title"] = "c"
	}
	var res pipeline.Result
	err := tenancy.InTenantTx(context.Background(), e.app, f.id, func(tx pgx.Tx) error {
		var err error
		res, err = newPipeline(e, earlyClock).Write(context.Background(), tx, pipeline.Command{
			Op: pipeline.OpCreate, EntityKey: entityKey, Data: data, Actor: f.principal, Source: pipeline.SourceUser,
		})
		return err
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	return res.RecordID
}

func recordVersion(t *testing.T, e itEnv, id uuid.UUID) int64 {
	t.Helper()
	var v int64
	if err := e.super.QueryRow(context.Background(), `SELECT version FROM records WHERE id = $1`, id).Scan(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

// update patches a contract through the pipeline with the save path's clock
// now, as source.
func update(t *testing.T, e itEnv, f tenantFx, id uuid.UUID, patch map[string]any, now func() time.Time, source pipeline.Source) {
	t.Helper()
	cmd := pipeline.Command{Op: pipeline.OpUpdate, EntityKey: entityKey, RecordID: id, ExpectedVersion: recordVersion(t, e, id),
		Data: patch, Actor: f.principal, Source: source}
	if source == pipeline.SourceWorkflow {
		cmd.Actor = identity.Principal{TenantID: f.id, Kind: identity.PrincipalKindSystem}
		cmd.Causation = outbox.Causation{OriginID: uuid.New(), Depth: 1}
		cmd.IdempotencyKey = "wf:" + uuid.NewString()
	}
	if err := tenancy.InTenantTx(context.Background(), e.app, f.id, func(tx pgx.Tx) error {
		_, err := newPipeline(e, now).Write(context.Background(), tx, cmd)
		return err
	}); err != nil {
		t.Fatalf("update %v: %v", patch, err)
	}
}

// newWorkflowDefinition creates a bare workflow definition on the contract
// type, with no version yet.
func newWorkflowDefinition(t *testing.T, e itEnv, f tenantFx) uuid.UUID {
	t.Helper()
	id := uuid.New()
	mustExec(t, e.super, `WITH w AS (INSERT INTO workflow_definitions (tenant_id, id, key, entity_definition_id, current_version, created_by)
			VALUES ($1, $2, $3, $4, 1, $5) RETURNING tenant_id, id)
		INSERT INTO audit_log (tenant_id, id, domain, action, subject_type, subject_id, actor_system, source, content_sha256)
		SELECT tenant_id, gen_random_uuid(), 'config', 'create', 'workflow_definition', id, 'system', 'system', sha256(''::bytea) FROM w`,
		f.id, id, "wf_"+strings.ReplaceAll(id.String(), "-", ""), f.entity, f.principal.PrincipalID)
	return id
}

// publishVersion publishes version n of def, triggered on on with trigger
// as the body's trigger member, makes it current, and returns its id.
func publishVersion(t *testing.T, conn interface {
	Exec(context.Context, string, ...any) (pgconnCommandTag, error)
}, f tenantFx, def uuid.UUID, n int, on, trigger string) uuid.UUID {
	t.Helper()
	version := uuid.New()
	body := `{"format": "v1", "trigger": ` + trigger + `}`
	if _, err := conn.Exec(context.Background(), `WITH v AS (INSERT INTO workflow_definition_versions (tenant_id, id, definition_id, version, body, body_sha256,
				step_ids, trigger_on, trigger_entity_definition_id, published_by)
				VALUES ($1, $2, $3, $4, $5::text::json, sha256(convert_to($5::text, 'UTF8')), '{}', $6, $7, $8)
				RETURNING tenant_id, definition_id, version),
			d AS (UPDATE workflow_definitions w SET current_version = v.version FROM v
				WHERE w.tenant_id = v.tenant_id AND w.id = v.definition_id RETURNING w.id)
		INSERT INTO audit_log (tenant_id, id, domain, action, subject_type, subject_id, version_after, actor_system, source, content_sha256)
		SELECT tenant_id, gen_random_uuid(), 'config', 'publish', 'workflow_definition', definition_id, version, 'system', 'system', sha256(''::bytea) FROM v`,
		f.id, version, def, n, body, on, f.entity, f.principal.PrincipalID); err != nil {
		t.Fatalf("publish version %d: %v", n, err)
	}
	return version
}

func dueTrigger(offset, when string) string {
	tr := `{"on": "date.due", "entity": "` + entityKey + `", "field": "end_date", "offset": "` + offset + `"`
	if when != "" {
		tr += `, "when": ` + when
	}
	return tr + `}`
}

// dueDef is a published date.due definition and its sweep state row, as
// publishing (P19-07) will write them.
type dueDef struct {
	id, version uuid.UUID
}

// publishDue publishes a date.due definition with offset and when, and its
// date_sweep_state row with sweep_from (nil: none).
func publishDue(t *testing.T, e itEnv, f tenantFx, offset, when string, sweepFrom *string) dueDef {
	t.Helper()
	d := dueDef{id: newWorkflowDefinition(t, e, f)}
	d.version = publishVersion(t, superExec{e.super}, f, d.id, 1, "date.due", dueTrigger(offset, when))
	mustExec(t, e.super, `INSERT INTO date_sweep_state (tenant_id, definition_id, sweep_from) VALUES ($1, $2, $3::date)`,
		f.id, d.id, sweepFrom)
	return d
}

// asTenant is a context with tenant as the worker guard's verified tenant.
func asTenant(tenant uuid.UUID) context.Context {
	return workerguard.ContextWithTenant(context.Background(), tenant)
}

// logBuffer collects the sweep's JSON log lines, without the time attribute
// (the only date a line may carry is when it was written).
type logBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *logBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *logBuffer) lines() []map[string]any {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []map[string]any
	for _, l := range strings.Split(strings.TrimSpace(b.buf.String()), "\n") {
		if l == "" {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(l), &m); err == nil {
			out = append(out, m)
		}
	}
	return out
}

func (b *logBuffer) text() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func (b *logBuffer) logger() *slog.Logger {
	return slog.New(slog.NewJSONHandler(b, &slog.HandlerOptions{Level: slog.LevelDebug,
		ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
			if a.Key == slog.TimeKey {
				return slog.Attr{}
			}
			return a
		}}))
}

// sweeper is the tenant's Sweeper at now, as nava_worker.
func sweeper(e itEnv, now time.Time, log *slog.Logger) *datesweep.Sweeper {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &datesweep.Sweeper{Pool: e.worker, Records: recordports.DateSweepRecords{}, Now: func() time.Time { return now }, Log: log}
}

// sweep runs one sweep of f at now and fails the test on an error.
func sweep(t *testing.T, e itEnv, f tenantFx, now time.Time) datesweep.Result {
	t.Helper()
	r, err := sweeper(e, now, nil).Sweep(asTenant(f.id))
	if err != nil {
		t.Fatalf("sweep at %s: %v", now, err)
	}
	return r
}

// at is midday UTC on day, a 2006-01-02 date.
func at(day string) time.Time {
	d, err := time.Parse("2006-01-02", day)
	if err != nil {
		panic(err)
	}
	return d.Add(12 * time.Hour)
}

// fired is every date_trigger_fired row of record and def, "<date> <outcome>".
func fired(t *testing.T, e itEnv, record uuid.UUID, def uuid.UUID) []string {
	t.Helper()
	rows, err := e.super.Query(context.Background(), `SELECT due_value::text || ' ' || outcome FROM date_trigger_fired
		WHERE record_id = $1 AND definition_id = $2 ORDER BY due_value`, record, def)
	if err != nil {
		t.Fatal(err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// starts counts the interpreter start rows of version on record (uuid.Nil:
// any record).
func starts(t *testing.T, e itEnv, version, record uuid.UUID) int {
	t.Helper()
	if record == uuid.Nil {
		return count(t, e.super, `SELECT count(*) FROM outbox WHERE kind = $1 AND payload->>'definition_version_id' = $2`,
			outbox.InterpreterKind, version.String())
	}
	return count(t, e.super, `SELECT count(*) FROM outbox WHERE kind = $1 AND payload->>'definition_version_id' = $2
		AND payload->>'record_id' = $3`, outbox.InterpreterKind, version.String(), record.String())
}

// sweptThrough is the state row's swept_through, "" for NULL.
func sweptThrough(t *testing.T, e itEnv, f tenantFx, d dueDef) string {
	t.Helper()
	var s *string
	if err := e.super.QueryRow(context.Background(), `SELECT swept_through::text FROM date_sweep_state
		WHERE tenant_id = $1 AND definition_id = $2`, f.id, d.id).Scan(&s); err != nil {
		t.Fatal(err)
	}
	if s == nil {
		return ""
	}
	return *s
}

// superExec adapts *pgx.Conn to publishVersion's interface.
type superExec struct{ c *pgx.Conn }

func (s superExec) Exec(ctx context.Context, sql string, args ...any) (pgconnCommandTag, error) {
	_, err := s.c.Exec(ctx, sql, args...)
	return pgconnCommandTag{}, err
}

// txExec adapts a pgx.Tx to publishVersion's interface.
type txExec struct{ tx pgx.Tx }

func (s txExec) Exec(ctx context.Context, sql string, args ...any) (pgconnCommandTag, error) {
	_, err := s.tx.Exec(ctx, sql, args...)
	return pgconnCommandTag{}, err
}

// pgconnCommandTag stands for the command tag publishVersion never reads.
type pgconnCommandTag struct{}
