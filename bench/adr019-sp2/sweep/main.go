// Command sweep is SP-2's (TICK-1583) stand-in for one date.sweep activity
// (ADR-019 D11, annex 2, TICK-1577 section 5), one worker, no workflow runs:
// it reads pages of 500 due records in a REPEATABLE READ read-only
// transaction, and settles each record in its own READ COMMITTED transaction
// (record lock, re-read of the date and the definition's version, the fired
// row, the ClaimRootStart claim and the outbox row). It prints the time per
// page and per record. Spike code: P19-04 builds the real one.
//
//	sweep -dsn 'host=/var/run/postgresql user=nava_worker dbname=nava' \
//	      -k 1 -storage side|slot -from 2029-06-14 -to 2029-06-15
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// The page read: the field's state and storage, then up to 500 due records
// after the last one read, fired ones left out, in (date, record id) order.
// The bare column is compared with bounds computed in Go (annex 2).
const (
	fieldSQL = `SELECT state, storage FROM record_index_fields WHERE tenant_id = $1 AND id = $2`
	pageSide = `SELECT v.record_id, v.value FROM rfv_ts v
 WHERE v.tenant_id = $1 AND v.field_id = $2 AND v.value > $3 AND v.value <= $4
   AND (v.value, v.record_id) > ($5, $6)
   AND NOT EXISTS (SELECT 1 FROM date_trigger_fired f
                    WHERE f.tenant_id = v.tenant_id AND f.record_id = v.record_id AND f.definition_id = $7
                      AND f.due_value = (v.value AT TIME ZONE 'UTC')::date)
 ORDER BY v.value, v.record_id LIMIT 500`
	pageSlot = `SELECT r.id, r.px_ts_1 FROM records r
 WHERE r.tenant_id = $1 AND r.entity_definition_id = $8 AND r.px_ts_1 > $3 AND r.px_ts_1 <= $4
   AND (r.px_ts_1, r.id) > ($5, $6) AND $2::uuid IS NOT NULL
   AND NOT EXISTS (SELECT 1 FROM date_trigger_fired f
                    WHERE f.tenant_id = r.tenant_id AND f.record_id = r.id AND f.definition_id = $7
                      AND f.due_value = (r.px_ts_1 AT TIME ZONE 'UTC')::date)
 ORDER BY r.px_ts_1, r.id LIMIT 500`

	// One record: cascade's lockRecordSQL, the date again, the definition.
	lockSQL = `SELECT causation_depth, version FROM records WHERE id = $1 AND tenant_id = $2 FOR UPDATE`
	reSide  = `SELECT value FROM rfv_ts WHERE tenant_id = $1 AND record_id = $2 AND field_id = $3 AND ord = 0`
	reSlot  = `SELECT px_ts_1 FROM records WHERE tenant_id = $1 AND id = $2`
	defSQL  = `SELECT v.id FROM workflow_definitions d JOIN workflow_definition_versions v
 ON v.tenant_id = d.tenant_id AND v.definition_id = d.id AND v.version = d.current_version
 WHERE d.tenant_id = $1 AND d.id = $2`
	firedSQL = `INSERT INTO date_trigger_fired (tenant_id, record_id, definition_id, due_value, outcome)
VALUES ($1, $2, $3, $4, 'started') ON CONFLICT DO NOTHING`
	claimSQL = `INSERT INTO cascade_start (tenant_id, causation_origin_id, record_id, definition_id, outbox_id)
VALUES ($1, $2, $3, $4, $5) ON CONFLICT DO NOTHING RETURNING outbox_id`
	outboxSQL = `INSERT INTO outbox (id, tenant_id, kind, kind_version, dedupe_key, target_key, target_seq,
    causation_id, causation_depth, payload)
VALUES ($1, $2, 'nava.interpreter', 1, $3, $4, 0, $5, 0, $6)
ON CONFLICT (tenant_id, dedupe_key) DO NOTHING`
)

type due struct {
	id    uuid.UUID
	value time.Time
}

type args struct {
	dsn, storage string
	k            int
	from, to     time.Time
}

func main() {
	var a args
	var from, to string
	flag.StringVar(&a.dsn, "dsn", "host=/var/run/postgresql user=nava_worker dbname=nava", "connection string")
	flag.IntVar(&a.k, "k", 1, "tenant number (02_seed.sql)")
	flag.StringVar(&a.storage, "storage", "side", "side (rfv_ts, end_date) or slot (px_ts_1, renew_date)")
	flag.StringVar(&from, "from", "", "due window start, exclusive, YYYY-MM-DD")
	flag.StringVar(&to, "to", "", "due window end, inclusive, YYYY-MM-DD")
	flag.Parse()
	var err error
	if a.from, err = time.Parse(time.DateOnly, from); err == nil {
		a.to, err = time.Parse(time.DateOnly, to)
	}
	if err == nil {
		err = run(context.Background(), a)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "sweep:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, a args) error {
	conn, err := pgx.Connect(ctx, a.dsn)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close(ctx) }()
	ids, err := lookupIDs(ctx, conn, a)
	if err != nil {
		return err
	}
	var (
		last      = due{value: a.from}
		perRecord []time.Duration
		perPage   []time.Duration
		fired     int
	)
	start := time.Now()
	for {
		t0 := time.Now()
		page, err := readPage(ctx, conn, a, ids, last)
		if err != nil {
			return err
		}
		perPage = append(perPage, time.Since(t0))
		if len(page) == 0 {
			break
		}
		for _, d := range page {
			t1 := time.Now()
			ok, err := settle(ctx, conn, a, ids, d)
			if err != nil {
				return fmt.Errorf("record %s: %w", d.id, err)
			}
			perRecord = append(perRecord, time.Since(t1))
			if ok {
				fired++
			}
		}
		last = page[len(page)-1]
	}
	total := time.Since(start)
	fmt.Printf("RESULT sweep storage=%s tenant=%d records=%d fired=%d pages=%d total_s=%.1f per_record_ms mean=%.2f p50=%.2f p95=%.2f p99=%.2f page_ms p50=%.1f max=%.1f\n",
		a.storage, a.k, len(perRecord), fired, len(perPage), total.Seconds(),
		ms(mean(perRecord)), ms(pct(perRecord, 50)), ms(pct(perRecord, 95)), ms(pct(perRecord, 99)),
		ms(pct(perPage, 50)), ms(pct(perPage, 100)))
	return nil
}

// ids are the tenant's rows the sweep names, derived as 02_seed.sql does.
type ids struct {
	tenant, field, definition, entity uuid.UUID
}

func lookupIDs(ctx context.Context, conn *pgx.Conn, a args) (ids, error) {
	var x ids
	name := "end"
	if a.storage == "slot" {
		name = "renew"
	}
	q := `SELECT md5('t' || $1::int)::uuid, md5($1::int || '/f/' || $2)::uuid, md5($1::int || '/wd/' || $2)::uuid, md5($1::int || '/ed')::uuid`
	err := conn.QueryRow(ctx, q, a.k, name).Scan(&x.tenant, &x.field, &x.definition, &x.entity)
	return x, err
}

func readPage(ctx context.Context, conn *pgx.Conn, a args, x ids, last due) ([]due, error) {
	tx, err := conn.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err = tx.Exec(ctx, `SELECT set_config('app.tenant_id', $1, true)`, x.tenant.String()); err != nil {
		return nil, err
	}
	var state, storage string
	if err = tx.QueryRow(ctx, fieldSQL, x.tenant, x.field).Scan(&state, &storage); err != nil {
		return nil, fmt.Errorf("field: %w", err)
	}
	if storage != a.storage || (state != "ready" && state != "promoting" && state != "demoting") {
		return nil, fmt.Errorf("field is %s/%s, want %s and readable", state, storage, a.storage)
	}
	q, params := pageSide, []any{x.tenant, x.field, a.from, a.to, last.value, last.id, x.definition}
	if a.storage == "slot" {
		q, params = pageSlot, append(params, x.entity)
	}
	rows, err := tx.Query(ctx, q, params...)
	if err != nil {
		return nil, err
	}
	page, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (due, error) {
		var d due
		return d, r.Scan(&d.id, &d.value)
	})
	if err != nil {
		return nil, err
	}
	return page, tx.Commit(ctx)
}

// settle fires one record in its own transaction. It returns false when the
// record is no longer due.
func settle(ctx context.Context, conn *pgx.Conn, a args, x ids, d due) (bool, error) {
	tx, err := conn.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err = tx.Exec(ctx, `SELECT set_config('app.tenant_id', $1, true)`, x.tenant.String()); err != nil {
		return false, err
	}
	var depth *int16
	var version int64
	if err = tx.QueryRow(ctx, lockSQL, d.id, x.tenant).Scan(&depth, &version); err != nil {
		return false, fmt.Errorf("lock: %w", err)
	}
	var now *time.Time
	if a.storage == "slot" {
		err = tx.QueryRow(ctx, reSlot, x.tenant, d.id).Scan(&now)
	} else {
		err = tx.QueryRow(ctx, reSide, x.tenant, d.id, x.field).Scan(&now)
	}
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && (now == nil || !now.Equal(d.value))) {
		return false, tx.Commit(ctx)
	}
	if err != nil {
		return false, fmt.Errorf("re-read: %w", err)
	}
	var versionID uuid.UUID
	if err = tx.QueryRow(ctx, defSQL, x.tenant, x.definition).Scan(&versionID); err != nil {
		return false, fmt.Errorf("definition: %w", err)
	}
	dueValue := d.value.UTC().Format(time.DateOnly)
	if _, err = tx.Exec(ctx, firedSQL, x.tenant, d.id, x.definition, dueValue); err != nil {
		return false, fmt.Errorf("fired: %w", err)
	}
	origin, outboxID := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	var claimed uuid.UUID
	err = tx.QueryRow(ctx, claimSQL, x.tenant, origin, d.id, x.definition, outboxID).Scan(&claimed)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return false, fmt.Errorf("claim: %w", err)
	}
	payload := fmt.Sprintf(`{"definition_version_id":%q,"record_id":%q}`, versionID, d.id)
	dedupe := "date.due:" + x.definition.String() + ":" + d.id.String() + ":" + dueValue
	_, err = tx.Exec(ctx, outboxSQL, outboxID, x.tenant, dedupe, "nava.interpreter:"+outboxID.String(), origin, payload)
	if err != nil {
		return false, fmt.Errorf("outbox: %w", err)
	}
	return true, tx.Commit(ctx)
}

func ms(d time.Duration) float64 { return float64(d.Microseconds()) / 1000 }

func mean(ds []time.Duration) time.Duration {
	if len(ds) == 0 {
		return 0
	}
	var s time.Duration
	for _, d := range ds {
		s += d
	}
	return s / time.Duration(len(ds))
}

func pct(ds []time.Duration, p int) time.Duration {
	if len(ds) == 0 {
		return 0
	}
	s := append([]time.Duration(nil), ds...)
	sort.Slice(s, func(i, j int) bool { return s[i] < s[j] })
	i := (len(s)*p + 99) / 100
	if i < 1 {
		i = 1
	}
	return s[i-1]
}
