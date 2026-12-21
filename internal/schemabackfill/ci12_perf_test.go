//go:build perf

package schemabackfill_test

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.temporal.io/sdk/client"

	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/entitytypes"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
	"github.com/Navaladi2019/TicketingSystem/internal/records/pipeline"
	"github.com/Navaladi2019/TicketingSystem/internal/schemabackfill"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// CI-12 (ADR-009 R1, R5, R9; TICK-927) on a running stack, not the spike:
// the merged schema.backfill workflow, started by a real publish through the
// relay and run by the stack's nava-worker, rewrites CI12_N records of one
// type while CI12_WRITERS live writers update the same type through the real
// pipeline. It reports the live-write p95 before, during and after the job,
// the job's wall time, WAL bytes, records/audit_log growth, the sealer lag
// and the workflow's history length.
//
// It never runs in task test: build tag perf, and it skips without
// CI12_PG_URL. The pause start is the worker's own setting
// (NAVA_SCHEMA_BACKFILL_PAUSE_START), so a run at another pause is a worker
// restart and a second run; CI12_LABEL names the run in the output.
// docs/adr/ADR-009/spikes/ci-12-real/README.md has the procedure.
//
// Environment:
//
//	CI12_PG_URL        superuser, platform database: seeding and measuring (required)
//	CI12_APP_URL       nava_app: the publish and the live writers' transactions (required)
//	CI12_WORKER_URL    nava_worker: the live writers' pipeline runner (required)
//	CI12_TENANT        tenant id; default the oldest active tenant with an enabled principal
//	CI12_N             records (100000)
//	CI12_WRITERS       live writers (4)
//	CI12_CADENCE       pause between one writer's writes (20ms)
//	CI12_BASELINE      live writes alone before the publish (2m)
//	CI12_AFTER         live writes alone after the job (1m)
//	CI12_TIMEOUT       longest wait for the job (2h)
//	CI12_LABEL         run label, e.g. pause-500ms or pause-0 (run)
//	CI12_OUT           output directory (ci12-out)
//	CI12_TEMPORAL      host:port of the frontend; unset: no history count
//	CI12_TEMPORAL_NAMESPACE (nava), CI12_TEMPORAL_CERT, _KEY, _CA, _SERVER_NAME (temporal)
func TestCI12RealBackfill(t *testing.T) {
	c := ci12Config(t)
	ctx := context.Background()
	super, app, wpool := ci12Pool(t, c.pg, 8), ci12Pool(t, c.app, int32(c.writers+2)), ci12Pool(t, c.worker, int32(c.writers+2))

	res := ci12Result{Label: c.label, N: c.n, Writers: c.writers, Cadence: c.cadence.String(), Started: time.Now().UTC()}
	res.Host = ci12Host(t, super)
	tenant, principal := ci12Tenant(t, super, c.tenant)
	res.Tenant = tenant.String()

	// A fresh type at v1 and its records, each with its create entry (the
	// records commit check), set-based in batches.
	key := "ci12_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
	// The number prefix is unique per tenant: a fresh one a run.
	prefix := "Q"
	for range 5 {
		prefix += string(rune('A' + rand.IntN(26)))
	}
	ci12InTenant(t, app, tenant, func(tx pgx.Tx) error {
		_, err := entitytypes.Store{}.Create(ctx, tx, tenant, entitytypes.NewInput{
			Name: key, PublishedBy: principal, Definition: ci12Definition(key, prefix, ci12SchemaV1)})
		return err
	})
	var def uuid.UUID
	ci12Row(t, super, []any{&def}, "SELECT id FROM entity_definitions WHERE tenant_id = $1 AND key = $2", tenant, key)
	res.EntityKey = key
	seedStart := time.Now()
	for done := 0; done < c.n; done += 10000 {
		ci12Exec(t, super, ci12SeedSQL, tenant, def, done, min(10000, c.n-done), prefix)
	}
	ci12Exec(t, super, "ANALYZE records")
	res.SeedSeconds = time.Since(seedStart).Seconds()
	ids := ci12IDs(t, super, tenant, def)
	if len(ids) != c.n {
		t.Fatalf("seeded %d records, want %d", len(ids), c.n)
	}
	// The seed's own create entries go to the sealer first: the lag measured
	// during the job is the job's.
	res.SealerCatchUpSeconds = ci12WaitSealed(t, super, tenant, 15*time.Minute)

	// The seed leaves dead tuples, unset hint bits and dirty buffers: the
	// first pause-500ms run's baseline, taken straight after it, read 35.7 ms
	// p95 against 15.8 ms after the job. Settle them before the baseline,
	// then warm the writers up for 30 s and drop those writes.
	ci12Exec(t, super, "VACUUM (ANALYZE) records")
	ci12Exec(t, super, "CHECKPOINT")
	w := newCI12Writers(app, wpool, tenant, key, ids, c.cadence)
	w.start(c.writers)
	time.Sleep(30 * time.Second)
	_ = w.cut()
	walBaseline, baselineStart := ci12LSN(t, super), time.Now()
	time.Sleep(c.baseline)
	baseline := w.cut()

	walBefore := ci12LSN(t, super)
	// The live writers' own WAL rate, alone: subtracted from the job's
	// window to estimate the backfill's share.
	liveWALPerSec := float64(ci12WALDiff(t, super, walBefore, walBaseline)) / time.Since(baselineStart).Seconds()
	sizesBefore := ci12Sizes(t, super)
	publishedAt := time.Now()
	ci12InTenant(t, app, tenant, func(tx pgx.Tx) error {
		_, err := entitytypes.Store{}.Publish(ctx, tx, tenant, entitytypes.PublishInput{
			Key: key, PublishedBy: principal, Definition: ci12Definition(key, prefix, ci12SchemaV2)})
		return err
	})
	job := schemabackfill.Job{Tenant: tenant, Definition: def, Version: 2}
	res.WorkflowID = schemabackfill.WorkflowID(job)
	st := ci12Watch(t, super, job, c.timeout, &res)
	during := w.cut()
	walAfter := ci12LSN(t, super)
	sizesAfter := ci12Sizes(t, super)
	time.Sleep(c.after)
	after := w.cut()
	w.stop()

	res.Job = st
	res.PublishToEndSeconds = time.Since(publishedAt).Seconds() - c.after.Seconds()
	if st.Started != nil && st.Finished != nil {
		res.JobWallSeconds = st.Finished.Sub(*st.Started).Seconds()
	}
	res.WALBytes = ci12WALDiff(t, super, walAfter, walBefore)
	res.LiveWALBytesPerSec = int64(liveWALPerSec)
	res.BackfillWALBytesEst = max(0, res.WALBytes-int64(liveWALPerSec*res.PublishToEndSeconds))
	if st.Rewritten > 0 {
		res.WALBytesPerRewrite = res.BackfillWALBytesEst / st.Rewritten
	}
	res.SizesBefore, res.SizesAfter = sizesBefore, sizesAfter
	res.Baseline, res.During, res.After = baseline, during, after
	if baseline.P95ms > 0 {
		res.P95ChangePct = (during.P95ms/baseline.P95ms - 1) * 100
	}
	if after.P95ms > 0 {
		res.P95ChangeVsAfterPct = (during.P95ms/after.P95ms - 1) * 100
	}
	res.WriteErrors = w.errorCount()
	res.HistoryEvents, res.HistoryError = ci12History(c, res.WorkflowID)
	res.Triggers = ci12Triggers(res)

	ci12Write(t, c.out, res)
	if st.State != "done" {
		t.Errorf("job ended %q, want done", st.State)
	}
}

type ci12Conf struct {
	pg, app, worker, label, out                    string
	tenant                                         string
	n, writers                                     int
	cadence, baseline, after, timeout              time.Duration
	temporal, namespace, cert, key, ca, serverName string
}

func ci12Config(t *testing.T) ci12Conf {
	t.Helper()
	get := func(k, def string) string {
		if v := os.Getenv(k); v != "" {
			return v
		}
		return def
	}
	c := ci12Conf{pg: os.Getenv("CI12_PG_URL"), app: os.Getenv("CI12_APP_URL"), worker: os.Getenv("CI12_WORKER_URL"),
		tenant: os.Getenv("CI12_TENANT"), label: get("CI12_LABEL", "run"), out: get("CI12_OUT", "ci12-out"),
		temporal: os.Getenv("CI12_TEMPORAL"), namespace: get("CI12_TEMPORAL_NAMESPACE", "nava"),
		cert: os.Getenv("CI12_TEMPORAL_CERT"), key: os.Getenv("CI12_TEMPORAL_KEY"), ca: os.Getenv("CI12_TEMPORAL_CA"),
		serverName: get("CI12_TEMPORAL_SERVER_NAME", "temporal")}
	if c.pg == "" {
		t.Skip("CI12_PG_URL is not set: CI-12 runs only against a stack (docs/adr/ADR-009/spikes/ci-12-real/README.md)")
	}
	if c.app == "" || c.worker == "" {
		t.Fatal("CI12_APP_URL and CI12_WORKER_URL are required")
	}
	num := func(k string, def int) int {
		n, err := strconv.Atoi(get(k, strconv.Itoa(def)))
		if err != nil || n < 1 {
			t.Fatalf("%s must be a positive integer", k)
		}
		return n
	}
	dur := func(k string, def time.Duration) time.Duration {
		d, err := time.ParseDuration(get(k, def.String()))
		if err != nil || d < 0 {
			t.Fatalf("%s must be a duration", k)
		}
		return d
	}
	c.n, c.writers = num("CI12_N", 100000), num("CI12_WRITERS", 4)
	c.cadence, c.baseline = dur("CI12_CADENCE", 20*time.Millisecond), dur("CI12_BASELINE", 2*time.Minute)
	c.after, c.timeout = dur("CI12_AFTER", time.Minute), dur("CI12_TIMEOUT", 2*time.Hour)
	return c
}

const (
	ci12SchemaV1 = `{"$schema": "https://json-schema.org/draft/2020-12/schema", "type": "object", "additionalProperties": false,
  "required": ["title", "priority"],
  "properties": {"title": {"type": "string", "minLength": 1}, "status": {"type": "string", "enum": ["open", "closed"]},
    "priority": {"type": "string", "enum": ["low", "high"], "default": "low"}, "summary": {"type": "string"}}}`
	ci12SchemaV2 = `{"$schema": "https://json-schema.org/draft/2020-12/schema", "type": "object", "additionalProperties": false,
  "required": ["title", "priority"],
  "properties": {"title": {"type": "string", "minLength": 1}, "status": {"type": "string", "enum": ["open", "closed"]},
    "priority": {"type": "string", "enum": ["low", "high"], "default": "low"}, "summary": {"type": "string"},
    "channel": {"type": "string", "default": "email"}}}`
)

func ci12Definition(key, prefix, schema string) metadata.Definition {
	return metadata.Definition{
		Key: key, Schema: json.RawMessage(schema), NumberPrefix: prefix,
		FixedColumns: map[string]string{"status": metadata.ColumnState},
		States: metadata.StateModel{Initial: "open", States: []string{"open", "closed"},
			Transitions: []metadata.Transition{{From: "open", To: "closed"}}},
	}
}

// ci12SeedSQL writes $4 v1 records numbered from $3 + 1, each with its
// create entry: tenant $1, type $2, number prefix $5. A summary of about 300 bytes gives the
// rows a realistic width.
const ci12SeedSQL = `WITH r AS (
	INSERT INTO records (tenant_id, id, entity_definition_id, version, schema_version, number, state, data)
	SELECT $1, gen_random_uuid(), $2, 1, 1, $5 || '-' || ($3::int + g), 'open',
		jsonb_build_object('title', 'ci12 record ' || ($3::int + g), 'priority', 'low', 'summary', repeat('s', 300))
	FROM generate_series(1, $4::int) g
	RETURNING tenant_id, id, version)
INSERT INTO audit_log (tenant_id, id, domain, action, subject_type, subject_id, version_after, actor_system, source)
SELECT tenant_id, gen_random_uuid(), 'record', 'create', 'record', id, version, 'system', 'system' FROM r`

// ci12Writers are the live writers: each updates a random record of the
// type through the real pipeline, one transaction a write, then waits the
// cadence. cut returns the latencies since the last cut.
type ci12Writers struct {
	app, worker *pgxpool.Pool
	tenant      uuid.UUID
	key         string
	ids         []uuid.UUID
	cadence     time.Duration
	pipe        *pipeline.Pipeline

	mu     sync.Mutex
	lat    []time.Duration
	errs   int
	stopCh chan struct{}
	wg     sync.WaitGroup
}

func newCI12Writers(app, worker *pgxpool.Pool, tenant uuid.UUID, key string, ids []uuid.UUID, cadence time.Duration) *ci12Writers {
	return &ci12Writers{app: app, worker: worker, tenant: tenant, key: key, ids: ids, cadence: cadence,
		pipe: pipeline.New(authz.ACL{Policies: authz.PolicyStore{}, Definitions: entitytypes.Store{}}, entitytypes.Store{}, pipeline.NoopSink{},
			pipeline.PoolRunner{Pool: worker}, pipeline.SystemClock{}),
		stopCh: make(chan struct{})}
}

func (w *ci12Writers) start(n int) {
	for i := range n {
		w.wg.Go(func() {
			r := rand.New(rand.NewPCG(uint64(i), 927))
			for k := 0; ; k++ {
				select {
				case <-w.stopCh:
					return
				default:
				}
				id := w.ids[r.IntN(len(w.ids))]
				begin := time.Now()
				err := w.write(id, fmt.Sprintf("w%d-%d", i, k))
				d := time.Since(begin)
				w.mu.Lock()
				if err != nil {
					w.errs++
				} else {
					w.lat = append(w.lat, d)
				}
				w.mu.Unlock()
				time.Sleep(w.cadence)
			}
		})
	}
}

// write is one live update; a version conflict with the job re-reads and
// retries, and the retries count in the latency, as a client's would.
func (w *ci12Writers) write(id uuid.UUID, val string) error {
	ctx := context.Background()
	for range 20 {
		err := tenancy.InTenantTx(ctx, w.app, w.tenant, func(tx pgx.Tx) error {
			var version int64
			if err := tx.QueryRow(ctx, "SELECT version FROM records WHERE tenant_id = $1 AND id = $2", w.tenant, id).Scan(&version); err != nil {
				return err
			}
			_, err := w.pipe.Write(ctx, tx, pipeline.Command{Op: pipeline.OpUpdate, EntityKey: w.key, RecordID: id,
				ExpectedVersion: version, Data: map[string]any{"summary": val},
				Actor: identity.Principal{TenantID: w.tenant, Kind: identity.PrincipalKindSystem}, Source: pipeline.SourceSystem})
			return err
		})
		if errors.Is(err, pipeline.ErrVersionConflict) || errors.Is(err, pipeline.ErrRetryable) {
			continue
		}
		return err
	}
	return errors.New("ci12: 20 conflicts in a row")
}

func (w *ci12Writers) cut() ci12Latency {
	w.mu.Lock()
	lat := w.lat
	w.lat = nil
	w.mu.Unlock()
	return ci12Summarize(lat)
}

func (w *ci12Writers) stop() { close(w.stopCh); w.wg.Wait() }

func (w *ci12Writers) errorCount() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.errs
}

type ci12Latency struct {
	Writes                     int
	P50ms, P95ms, P99ms, Maxms float64
}

func ci12Summarize(lat []time.Duration) ci12Latency {
	if len(lat) == 0 {
		return ci12Latency{}
	}
	slices.Sort(lat)
	q := func(p float64) float64 {
		return float64(lat[min(len(lat)-1, int(p*float64(len(lat))))].Microseconds()) / 1000
	}
	return ci12Latency{Writes: len(lat), P50ms: q(0.50), P95ms: q(0.95), P99ms: q(0.99), Maxms: q(1)}
}

type ci12Job struct {
	State                      string
	Rewritten, Skipped, Failed int64
	Started, Finished          *time.Time
}

type ci12Sample struct {
	At             time.Time
	State          string
	Rewritten      int64
	SealerLagSecs  float64
	UnsealedOldest *time.Time
}

// ci12Watch samples the job and the sealer lag every 5 s until the job
// ends, and keeps the samples and the largest lag in res.
func ci12Watch(t *testing.T, p *pgxpool.Pool, j schemabackfill.Job, timeout time.Duration, res *ci12Result) ci12Job {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		var s ci12Job
		err := p.QueryRow(context.Background(), `SELECT state, rewritten, skipped, failed, started_at, finished_at
			FROM schema_backfills WHERE tenant_id = $1 AND entity_definition_id = $2 AND target_version = $3`,
			j.Tenant, j.Definition, j.Version).Scan(&s.State, &s.Rewritten, &s.Skipped, &s.Failed, &s.Started, &s.Finished)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			t.Fatal(err)
		}
		lag, oldest := ci12Lag(t, p, j.Tenant)
		res.Samples = append(res.Samples, ci12Sample{At: time.Now().UTC(), State: s.State, Rewritten: s.Rewritten,
			SealerLagSecs: lag, UnsealedOldest: oldest})
		res.SealerLagMaxSecs = max(res.SealerLagMaxSecs, lag)
		switch s.State {
		case "done", "failed_records", "superseded":
			return s
		}
		if time.Now().After(deadline) {
			t.Errorf("job still %q after %v", s.State, timeout)
			return s
		}
		time.Sleep(5 * time.Second)
	}
}

// ci12Lag is the sealer lag as audit_unsealed_oldest_seconds measures it
// (internal/audit/seal oldestUnsealedSQL): now minus the tenant's oldest
// unsealed entry, 0 when every entry is sealed.
func ci12Lag(t *testing.T, p *pgxpool.Pool, tenant uuid.UUID) (float64, *time.Time) {
	t.Helper()
	var oldest *time.Time
	ci12Row(t, p, []any{&oldest}, "SELECT min(occurred_at) FROM audit_log WHERE tenant_id = $1 AND sealed_at IS NULL", tenant)
	if oldest == nil {
		return 0, nil
	}
	return time.Since(*oldest).Seconds(), oldest
}

// ci12WaitSealed waits until the tenant has no unsealed entry (or limit) and
// returns how long it took.
func ci12WaitSealed(t *testing.T, p *pgxpool.Pool, tenant uuid.UUID, limit time.Duration) float64 {
	t.Helper()
	begin := time.Now()
	for time.Since(begin) < limit {
		if lag, _ := ci12Lag(t, p, tenant); lag == 0 {
			break
		}
		time.Sleep(5 * time.Second)
	}
	return time.Since(begin).Seconds()
}

func ci12LSN(t *testing.T, p *pgxpool.Pool) string {
	t.Helper()
	var lsn string
	ci12Row(t, p, []any{&lsn}, "SELECT pg_current_wal_lsn()::text")
	return lsn
}

func ci12WALDiff(t *testing.T, p *pgxpool.Pool, after, before string) int64 {
	t.Helper()
	var n int64
	ci12Row(t, p, []any{&n}, "SELECT pg_wal_lsn_diff($1::pg_lsn, $2::pg_lsn)::bigint", after, before)
	return n
}

// ci12Sizes is the total size, indexes and TOAST included, of records and
// audit_log over all their partitions, and of the backfill queue.
func ci12Sizes(t *testing.T, p *pgxpool.Pool) map[string]int64 {
	t.Helper()
	out := map[string]int64{}
	for _, rel := range []string{"records", "audit_log", "schema_backfill_pending"} {
		var n int64
		// pg_partition_tree is empty for a plain table.
		ci12Row(t, p, []any{&n}, `SELECT CASE WHEN c.relkind = 'p'
			THEN (SELECT coalesce(sum(pg_total_relation_size(relid)), 0) FROM pg_partition_tree(c.oid))
			ELSE pg_total_relation_size(c.oid) END::bigint FROM pg_class c WHERE c.oid = $1::regclass`, rel)
		out[rel] = n
	}
	return out
}

func ci12History(c ci12Conf, id string) (int64, string) {
	if c.temporal == "" {
		return 0, "CI12_TEMPORAL not set: run `temporal workflow describe -w " + id + "` and read historyLength"
	}
	opts := client.Options{HostPort: c.temporal, Namespace: c.namespace}
	if c.cert != "" {
		pair, err := tls.LoadX509KeyPair(c.cert, c.key)
		if err != nil {
			return 0, err.Error()
		}
		roots := x509.NewCertPool()
		if pem, err := os.ReadFile(c.ca); err == nil {
			roots.AppendCertsFromPEM(pem)
		}
		opts.ConnectionOptions.TLS = &tls.Config{Certificates: []tls.Certificate{pair}, RootCAs: roots,
			ServerName: c.serverName, MinVersion: tls.VersionTLS12}
	}
	cl, err := client.Dial(opts)
	if err != nil {
		return 0, err.Error()
	}
	defer cl.Close()
	d, err := cl.DescribeWorkflowExecution(context.Background(), id, "")
	if err != nil {
		return 0, err.Error()
	}
	return d.GetWorkflowExecutionInfo().GetHistoryLength(), ""
}

// ci12Triggers are ADR-009's revisit triggers against this run. R1's
// "+25% at pause 0" applies to a pause-0 run; the label says which run this
// is. R5's SLO is ADR-004 R-A2's alert, 600 s.
func ci12Triggers(r ci12Result) map[string]string {
	pf := func(tripped bool, why string) string {
		if tripped {
			return "TRIPPED: " + why
		}
		return "pass: " + why
	}
	out := map[string]string{
		"R1_p95": pf(r.P95ChangePct > 25 || r.P95ChangeVsAfterPct > 25, fmt.Sprintf("live p95 %+.1f%% vs before, %+.1f%% vs after (limit +25%%, run %s)",
			r.P95ChangePct, r.P95ChangeVsAfterPct, r.Label)),
		"R1_wall": pf(r.JobWallSeconds > 1800*float64(r.N)/100000,
			fmt.Sprintf("job wall %.0f s for %d records (limit 30 min per 100k)", r.JobWallSeconds, r.N)),
		"R5": pf(r.SealerLagMaxSecs > 600, fmt.Sprintf("max sealer lag %.0f s (ADR-004 R-A2 alert 600 s)", r.SealerLagMaxSecs)),
	}
	if r.HistoryError != "" {
		out["R9"] = "not measured: " + r.HistoryError
	} else {
		out["R9"] = pf(float64(r.HistoryEvents) > 25000*float64(r.N)/100000,
			fmt.Sprintf("%d history events for %d records (limit 25k per 100k)", r.HistoryEvents, r.N))
	}
	return out
}

type ci12Result struct {
	Label, Tenant, EntityKey, WorkflowID string
	N, Writers                           int
	Cadence                              string
	Started                              time.Time
	Host                                 map[string]string
	SeedSeconds, SealerCatchUpSeconds    float64
	Job                                  ci12Job
	JobWallSeconds, PublishToEndSeconds  float64
	WALBytes, WALBytesPerRewrite         int64
	LiveWALBytesPerSec                   int64
	BackfillWALBytesEst                  int64
	SizesBefore, SizesAfter              map[string]int64
	Baseline, During, After              ci12Latency
	P95ChangePct, P95ChangeVsAfterPct    float64
	WriteErrors                          int
	SealerLagMaxSecs                     float64
	HistoryEvents                        int64
	HistoryError                         string
	Triggers                             map[string]string
	Samples                              []ci12Sample
}

func ci12Host(t *testing.T, p *pgxpool.Pool) map[string]string {
	t.Helper()
	h := map[string]string{"harness_cpus": strconv.Itoa(runtime.NumCPU()), "harness_os": runtime.GOOS + "/" + runtime.GOARCH}
	var v string
	ci12Row(t, p, []any{&v}, "SELECT version()")
	h["postgres"] = v
	for _, s := range []string{"fsync", "synchronous_commit", "full_page_writes", "shared_buffers", "max_wal_size", "checkpoint_timeout"} {
		ci12Row(t, p, []any{&v}, "SELECT current_setting($1)", s)
		h[s] = v
	}
	return h
}

func ci12Tenant(t *testing.T, p *pgxpool.Pool, want string) (uuid.UUID, uuid.UUID) {
	t.Helper()
	var tenant, principal uuid.UUID
	q := `SELECT t.id, pr.id FROM tenants t JOIN principals pr ON pr.tenant_id = t.id AND pr.enabled
		WHERE t.state = 'active' AND ($1 = '' OR t.id::text = $1) ORDER BY t.created_at, pr.id LIMIT 1`
	ci12Row(t, p, []any{&tenant, &principal}, q, want)
	return tenant, principal
}

func ci12IDs(t *testing.T, p *pgxpool.Pool, tenant, def uuid.UUID) []uuid.UUID {
	t.Helper()
	rows, err := p.Query(context.Background(), "SELECT id FROM records WHERE tenant_id = $1 AND entity_definition_id = $2", tenant, def)
	if err != nil {
		t.Fatal(err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		t.Fatal(err)
	}
	return ids
}

func ci12Write(t *testing.T, dir string, r ci12Result) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	b, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "ci12-"+r.Label+".json")
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Logf("CI-12 %s: %d records, %d writers; p95 %.1f -> %.1f ms (%+.1f%%), after %.1f ms; job %.0f s (%s, %d rewritten, %d skipped, %d failed); "+
		"WAL %d B (%d B/rewrite); max sealer lag %.0f s; history %d %s; triggers %v; written %s",
		r.Label, r.N, r.Writers, r.Baseline.P95ms, r.During.P95ms, r.P95ChangePct, r.After.P95ms, r.JobWallSeconds, r.Job.State,
		r.Job.Rewritten, r.Job.Skipped, r.Job.Failed, r.WALBytes, r.WALBytesPerRewrite, r.SealerLagMaxSecs, r.HistoryEvents,
		r.HistoryError, r.Triggers, path)
}

func ci12Pool(t *testing.T, url string, maxConns int32) *pgxpool.Pool {
	t.Helper()
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal("ci12: a connection string does not parse")
	}
	cfg.MaxConns = maxConns
	p, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	return p
}

func ci12InTenant(t *testing.T, p *pgxpool.Pool, tenant uuid.UUID, fn func(pgx.Tx) error) {
	t.Helper()
	if err := tenancy.InTenantTx(context.Background(), p, tenant, fn); err != nil {
		t.Fatal(err)
	}
}

func ci12Exec(t *testing.T, p *pgxpool.Pool, sql string, args ...any) {
	t.Helper()
	if _, err := p.Exec(context.Background(), sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

func ci12Row(t *testing.T, p *pgxpool.Pool, dest []any, sql string, args ...any) {
	t.Helper()
	if err := p.QueryRow(context.Background(), sql, args...).Scan(dest...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}
