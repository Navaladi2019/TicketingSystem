package claimcheck

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Navaladi2019/TicketingSystem/internal/secret"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
)

// storeTimeout bounds one call of the store: half of the default workflow task
// timeout.
const storeTimeout = 5 * time.Second

type mac = [32]byte

// text is one value as the SDK's default converter encoded it.
type text struct {
	encoding string
	bytes    []byte
}

// macDomain keeps these MACs apart from the turn log's, which use the same key.
const macDomain = "nava.agent_payload.v1"

// macOf is the mac of t (ADR-012-E6 E6-2).
func macOf(key secret.Value, t text) (m mac, err error) {
	err = key.Expose(func(k []byte) error {
		h := hmac.New(sha256.New, k)
		// A Hash's Write never fails.
		_, _ = h.Write([]byte(macDomain + "\x00" + t.encoding + "\x00"))
		_, _ = h.Write(t.bytes)
		h.Sum(m[:0])
		return nil
	})
	return m, err
}

// loaded is what one read found. When the key or a wanted text is missing,
// state says why; otherwise it isn't read.
type loaded struct {
	key   secret.Value
	texts map[mac]text
	state RunState
}

// store is the database. Every call is one tenant transaction.
type store interface {
	// load reads the texts named by macs, or all of the run's if all is set,
	// and the key unless the caller has it.
	load(ctx context.Context, run workerguard.AgentRun, key secret.Value, macs []mac, all bool) (loaded, error)
	// save stores texts, insert-or-get, with the caller's key or else the
	// stored one. If there is no key, macs is nil and state says why.
	save(ctx context.Context, run workerguard.AgentRun, key secret.Value, texts []text) (macs []mac, used secret.Value, state RunState, err error)
	// state reads the run's row.
	state(ctx context.Context, run workerguard.AgentRun) (RunState, error)
}

type pgStore struct{ pool *pgxpool.Pool }

const (
	runStateSQL = `SELECT closed_at IS NOT NULL FROM agent_run WHERE tenant_id = $1 AND id = $2`
	runKeySQL   = `SELECT key FROM agent_run_key WHERE tenant_id = $1 AND run_id = $2`

	// The key comes with the texts in one query, on the first row only. Without
	// a key there is no row; with a key and no text, one row of NULLs.
	loadWithKeySQL = `SELECT CASE WHEN row_number() OVER () = 1 THEN k.key END, p.mac, p.encoding, p.bytes
FROM agent_run_key k
LEFT JOIN agent_payload p ON p.tenant_id = k.tenant_id AND p.run_id = k.run_id AND ($3 OR p.mac = ANY($4))
WHERE k.tenant_id = $1 AND k.run_id = $2`
	loadSQL = `SELECT NULL::bytea, mac, encoding, bytes FROM agent_payload
WHERE tenant_id = $1 AND run_id = $2 AND ($3 OR mac = ANY($4))`

	saveSQL = `INSERT INTO agent_payload (tenant_id, run_id, mac, encoding, bytes)
SELECT $1, $2, t.mac, t.encoding, t.bytes FROM unnest($3::bytea[], $4::text[], $5::bytea[]) AS t (mac, encoding, bytes)
ON CONFLICT DO NOTHING`
)

// foreignKeyViolation is the answer to a text whose run has no key any more.
const foreignKeyViolation = "23503"

// ReadRunState reads a run's own row by its id, in the caller's tenant
// transaction. forShare locks the row until the transaction ends, which every
// write for an agent needs (E1-6).
func ReadRunState(ctx context.Context, tx pgx.Tx, run workerguard.AgentRun, forShare bool) (RunState, error) {
	sql := runStateSQL
	if forShare {
		sql += " FOR SHARE"
	}
	var ended bool
	switch err := tx.QueryRow(ctx, sql, run.Tenant, run.ID).Scan(&ended); {
	case errors.Is(err, pgx.ErrNoRows):
		return RunMissing, nil
	case err != nil:
		return RunMissing, fmt.Errorf("claimcheck: read run: %w", err)
	case ended:
		return RunHasEnded, nil
	}
	return RunOpen, nil
}

// ReadRunKey reads a run's key in the caller's tenant transaction. Without one
// the error is ErrKeyMissing.
func ReadRunKey(ctx context.Context, tx pgx.Tx, run workerguard.AgentRun) (secret.Value, error) {
	var b []byte
	defer func() { clear(b) }()
	switch err := tx.QueryRow(ctx, runKeySQL, run.Tenant, run.ID).Scan(&b); {
	case errors.Is(err, pgx.ErrNoRows):
		return secret.Value{}, ErrKeyMissing
	case err != nil:
		return secret.Value{}, fmt.Errorf("claimcheck: read run key: %w", err)
	}
	return secret.NewValue(b)
}

func (s pgStore) tx(ctx context.Context, tenant uuid.UUID, fn func(context.Context, pgx.Tx) error) error {
	// A cancelled activity still has to store its error or result.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), storeTimeout)
	defer cancel()
	return tenancy.InTenantTx(ctx, s.pool, tenant, func(tx pgx.Tx) error { return fn(ctx, tx) })
}

func (s pgStore) load(ctx context.Context, run workerguard.AgentRun, key secret.Value, macs []mac, all bool) (out loaded, err error) {
	haveKey := hasKey(key)
	sql := loadWithKeySQL
	if haveKey {
		sql = loadSQL
	}
	want := make([][]byte, len(macs))
	for i := range macs {
		want[i] = macs[i][:]
	}
	err = s.tx(ctx, run.Tenant, func(ctx context.Context, tx pgx.Tx) error {
		out = loaded{key: key, texts: map[mac]text{}}
		rows, err := tx.Query(ctx, sql, run.Tenant, run.ID, all, want)
		if err != nil {
			return err
		}
		var (
			k, m, b []byte
			enc     *string
		)
		if _, err := pgx.ForEachRow(rows, []any{&k, &m, &enc, &b}, func() error {
			if k != nil {
				defer clear(k)
				if out.key, err = secret.NewValue(k); err != nil {
					return err
				}
			}
			if len(m) == len(mac{}) && enc != nil {
				out.texts[mac(m)] = text{encoding: *enc, bytes: b}
			}
			// The next row must not write into this one's slices.
			k, m, b = nil, nil, nil
			return nil
		}); err != nil {
			return err
		}
		complete := hasKey(out.key)
		for _, m := range macs {
			_, found := out.texts[m]
			complete = complete && found
		}
		if complete {
			return nil
		}
		out.state, err = ReadRunState(ctx, tx, run, false)
		return err
	})
	return out, err
}

func (s pgStore) save(ctx context.Context, run workerguard.AgentRun, key secret.Value, texts []text) (macs []mac, used secret.Value, state RunState, err error) {
	err = s.tx(ctx, run.Tenant, func(ctx context.Context, tx pgx.Tx) error {
		used = key
		if !hasKey(used) {
			var err error
			if used, err = ReadRunKey(ctx, tx, run); err != nil {
				return err
			}
		}
		macs = make([]mac, len(texts))
		sums, encodings, bodies := make([][]byte, len(texts)), make([]string, len(texts)), make([][]byte, len(texts))
		for i, t := range texts {
			var err error
			if macs[i], err = macOf(used, t); err != nil {
				return err
			}
			sums[i], encodings[i], bodies[i] = macs[i][:], t.encoding, t.bytes
			if bodies[i] == nil {
				bodies[i] = []byte{} // an empty value, not NULL
			}
		}
		_, err := tx.Exec(ctx, saveSQL, run.Tenant, run.ID, sums, encodings, bodies)
		return err
	})
	var pgErr *pgconn.PgError
	if errors.Is(err, ErrKeyMissing) || errors.As(err, &pgErr) && pgErr.Code == foreignKeyViolation {
		state, err = s.state(ctx, run)
		return nil, secret.Value{}, state, err
	}
	if err != nil {
		return nil, secret.Value{}, RunMissing, err
	}
	return macs, used, RunOpen, nil
}

func (s pgStore) state(ctx context.Context, run workerguard.AgentRun) (state RunState, err error) {
	err = s.tx(ctx, run.Tenant, func(ctx context.Context, tx pgx.Tx) error {
		state, err = ReadRunState(ctx, tx, run, false)
		return err
	})
	return state, err
}

// hasKey reports whether v holds a key: the zero Value holds none.
func hasKey(v secret.Value) bool { return v != secret.Value{} }
