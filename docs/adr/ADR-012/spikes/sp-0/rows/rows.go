// Package rows is the spike's data access: every read and write runs in its
// own tenant transaction under FORCE RLS, as the real tables will.
package rows

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"errors"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

//go:embed schema.sql
var Schema string

// Decisions of an ai_suggestion row.
const (
	Pending  = "pending"
	Approved = "approved"
	Rejected = "rejected"
)

// DB is the spike's store. The counters are the cost figure of criterion (h).
type DB struct {
	Pool         *pgxpool.Pool
	Loads, Saves atomic.Int64
	Slow         time.Duration // delays every blob read and write
}

func (d *DB) tx(ctx context.Context, tenant uuid.UUID, fn func(pgx.Tx) error) error {
	return tenancy.InTenantTx(ctx, d.Pool, tenant, fn)
}

func (d *DB) exec(ctx context.Context, tenant uuid.UUID, sql string, args ...any) error {
	return d.tx(ctx, tenant, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, sql, args...)
		return err
	})
}

// SavePayload is insert-or-get on (tenant, sha256), so a repeated encode
// writes no new row. The encoding is part of the hash.
func (d *DB) SavePayload(ctx context.Context, tenant uuid.UUID, encoding string, data []byte) ([32]byte, error) {
	d.Saves.Add(1)
	time.Sleep(d.Slow)
	sum := PayloadHash(encoding, data)
	return sum, d.exec(ctx, tenant, `INSERT INTO agent_payload (tenant_id, sha256, encoding, data)
VALUES ($1, $2, $3, $4) ON CONFLICT DO NOTHING`, tenant, sum[:], encoding, data)
}

func PayloadHash(encoding string, data []byte) [32]byte {
	return sha256.Sum256(append([]byte(encoding+"\x00"), data...))
}

func (d *DB) LoadPayload(ctx context.Context, tenant uuid.UUID, sum [32]byte) (encoding string, data []byte, err error) {
	d.Loads.Add(1)
	time.Sleep(d.Slow)
	err = d.tx(ctx, tenant, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT encoding, data FROM agent_payload WHERE tenant_id = $1 AND sha256 = $2`,
			tenant, sum[:]).Scan(&encoding, &data)
	})
	return encoding, data, err
}

// Run is one agent_run row.
type Run struct {
	ID           uuid.UUID
	Ticket       string
	CANPending   bool // continue as new while a confirmation is pending (criterion e)
	ProviderFail bool // the model provider fails with text in its error (criterion a)
	TimeoutMS    int
	Status       string
	Outcome      string
}

func (d *DB) RunOf(ctx context.Context, tenant uuid.UUID, workflowID string) (r Run, err error) {
	err = d.tx(ctx, tenant, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT id, ticket, can_pending, provider_fail, timeout_ms, status, outcome
FROM agent_run WHERE tenant_id = $1 AND workflow_id = $2`, tenant, workflowID).
			Scan(&r.ID, &r.Ticket, &r.CANPending, &r.ProviderFail, &r.TimeoutMS, &r.Status, &r.Outcome)
	})
	return r, err
}

func (d *DB) CreateRun(ctx context.Context, tenant uuid.UUID, workflowID string, r Run) error {
	return d.exec(ctx, tenant, `INSERT INTO agent_run (tenant_id, id, workflow_id, ticket, can_pending, provider_fail, timeout_ms)
VALUES ($1, $2, $3, $4, $5, $6, $7) ON CONFLICT DO NOTHING`,
		tenant, r.ID, workflowID, r.Ticket, r.CANPending, r.ProviderFail, r.TimeoutMS)
}

func (d *DB) CloseRun(ctx context.Context, tenant, run uuid.UUID, status, outcome string) error {
	return d.exec(ctx, tenant, `UPDATE agent_run SET status = $3, outcome = $4
WHERE tenant_id = $1 AND id = $2 AND status = 'running'`, tenant, run, status, outcome)
}

// Suggestion is a write waiting for a person.
type Suggestion struct {
	CallID, ConfirmID, Tool, Args, Decision string
}

func (d *DB) Stage(ctx context.Context, tenant, run uuid.UUID, s Suggestion) error {
	return d.exec(ctx, tenant, `INSERT INTO ai_suggestion (tenant_id, run_id, call_id, confirm_id, tool, args)
VALUES ($1, $2, $3, $4, $5, $6) ON CONFLICT DO NOTHING`, tenant, run, s.CallID, s.ConfirmID, s.Tool, s.Args)
}

func (d *DB) Suggestions(ctx context.Context, tenant, run uuid.UUID) (out []Suggestion, err error) {
	err = d.tx(ctx, tenant, func(tx pgx.Tx) error {
		rs, err := tx.Query(ctx, `SELECT call_id, confirm_id, tool, args, decision FROM ai_suggestion
WHERE tenant_id = $1 AND run_id = $2 ORDER BY call_id`, tenant, run)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rs, pgx.RowToStructByPos[Suggestion])
		return err
	})
	return out, err
}

// Decide records a person's decision once; a second one changes nothing.
func (d *DB) Decide(ctx context.Context, tenant, run uuid.UUID, tool, decision string) error {
	return d.tx(ctx, tenant, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE ai_suggestion SET decision = $4
WHERE tenant_id = $1 AND run_id = $2 AND tool = $3 AND decision = 'pending'`, tenant, run, tool, decision)
		if err == nil && tag.RowsAffected() != 1 {
			err = errors.New("no pending suggestion")
		}
		return err
	})
}

// ErrNotApproved refuses a write no person approved.
var ErrNotApproved = errors.New("no approved decision row")

// Apply is the idempotent write: one effect per key. It reads the decision row
// itself, so a workflow that lost its gate still writes nothing.
func (d *DB) Apply(ctx context.Context, tenant, run uuid.UUID, callID, key, tool string) error {
	return d.tx(ctx, tenant, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `INSERT INTO effect (tenant_id, key, tool) SELECT $1, $2, $3
WHERE EXISTS (SELECT FROM ai_suggestion WHERE tenant_id = $1 AND run_id = $4 AND call_id = $5 AND tool = $3 AND decision = 'approved')
ON CONFLICT (tenant_id, key) DO UPDATE SET attempts = effect.attempts + 1`, tenant, key, tool, run, callID)
		if err == nil && tag.RowsAffected() != 1 {
			err = ErrNotApproved
		}
		return err
	})
}

func (d *DB) CountModelCall(ctx context.Context, tenant, run uuid.UUID) error {
	return d.exec(ctx, tenant, `INSERT INTO model_call (tenant_id, run_id) VALUES ($1, $2)`, tenant, run)
}

// SaveTurn is insert-or-get on (run, turn_no); it returns the stored reply.
func (d *DB) SaveTurn(ctx context.Context, tenant, run uuid.UUID, turn int, reply string) error {
	return d.exec(ctx, tenant, `INSERT INTO agent_turn (tenant_id, run_id, turn_no, reply)
VALUES ($1, $2, $3, $4) ON CONFLICT DO NOTHING`, tenant, run, turn, reply)
}

func (d *DB) Turns(ctx context.Context, tenant, run uuid.UUID) (out []string, err error) {
	err = d.tx(ctx, tenant, func(tx pgx.Tx) error {
		rs, err := tx.Query(ctx, `SELECT reply FROM agent_turn WHERE tenant_id = $1 AND run_id = $2 ORDER BY turn_no`, tenant, run)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rs, pgx.RowTo[string])
		return err
	})
	return out, err
}

func (d *DB) SaveResult(ctx context.Context, tenant, run uuid.UUID, callID, result string) error {
	return d.exec(ctx, tenant, `INSERT INTO tool_result (tenant_id, run_id, call_id, result)
VALUES ($1, $2, $3, $4) ON CONFLICT DO NOTHING`, tenant, run, callID, result)
}

func (d *DB) Results(ctx context.Context, tenant, run uuid.UUID) (map[string]string, error) {
	out := map[string]string{}
	err := d.tx(ctx, tenant, func(tx pgx.Tx) error {
		rs, err := tx.Query(ctx, `SELECT call_id, result FROM tool_result WHERE tenant_id = $1 AND run_id = $2`, tenant, run)
		if err != nil {
			return err
		}
		var id, res string
		_, err = pgx.ForEachRow(rs, []any{&id, &res}, func() error { out[id] = res; return nil })
		return err
	})
	return out, err
}
