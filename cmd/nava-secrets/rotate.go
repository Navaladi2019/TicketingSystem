package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Navaladi2019/TicketingSystem/internal/secret"
	"github.com/Navaladi2019/TicketingSystem/internal/secret/open"
)

const (
	// wrapLock is the advisory lock that lets one transaction at a time change
	// wraps for a rotation (ADR-023 D11): two opposite drops at once would each
	// see the other's wrap and together delete both. The number is "nava" in
	// ASCII, then the digits of TICK-1665. The platform's other advisory locks
	// are hashes of a text, pairs of int4, and goose's 4097083626.
	wrapLock int64 = 0x6e617661_00001665

	maxPasses = 3
	pageSize  = 100
)

// limits are set in every transaction that changes wraps, and end with it
// (D11, D12): a customer's request waits 200 ms at most, and 5 s if this
// process freezes.
func limits() []string {
	return []string{
		"SET LOCAL lock_timeout = '200ms'",
		"SET LOCAL idle_in_transaction_session_timeout = '5s'",
		"SET LOCAL statement_timeout = '5s'",
	}
}

const (
	// rekeyPageSQL lists the secrets of some kinds that have no wrap under the
	// new key, with the wraps they have.
	rekeyPageSQL = `SELECT s.tenant_id, s.id, s.version, k.kek_id, k.wrapped_dek
FROM (SELECT tenant_id, id, version FROM tenant_secret s
	WHERE kind = ANY($1::text[]) AND (tenant_id, id) > ($2::uuid, $3::uuid)
	  AND NOT EXISTS (SELECT 1 FROM tenant_secret_key n WHERE n.tenant_id = s.tenant_id AND n.secret_id = s.id AND n.kek_id = $4)
	ORDER BY tenant_id, id LIMIT $5) s
LEFT JOIN tenant_secret_key k ON k.tenant_id = s.tenant_id AND k.secret_id = s.id
ORDER BY s.tenant_id, s.id, k.kek_id`

	addWrapSQL = `INSERT INTO tenant_secret_key (tenant_id, secret_id, kek_id, secret_version, wrapped_dek)
VALUES ($1, $2, $3, $4, $5) ON CONFLICT (tenant_id, secret_id, kek_id) DO NOTHING`

	dropPageSQL = `SELECT tenant_id, secret_id FROM tenant_secret_key
WHERE kek_id = $1 AND (tenant_id, secret_id) > ($2::uuid, $3::uuid) ORDER BY tenant_id, secret_id LIMIT $4`

	// dropWrapSQL is the guarded drop (D13): never without a wrap of the same
	// version under the target key. A wrap under any other key isn't enough.
	dropWrapSQL = `DELETE FROM tenant_secret_key o
WHERE o.tenant_id = $1 AND o.secret_id = $2 AND o.kek_id = $3
  AND EXISTS (SELECT 1 FROM tenant_secret_key n
	WHERE n.tenant_id = o.tenant_id AND n.secret_id = o.secret_id
	  AND n.secret_version = o.secret_version AND n.kek_id = $4)`

	unknownKindsSQL = `SELECT count(*) FROM tenant_secret WHERE kind <> ALL($1::text[])`
)

// errIsolation means the transaction wasn't READ COMMITTED. Under REPEATABLE
// READ, two drops lose every wrap even with the lock (T28c).
var errIsolation = errors.New("a rotation's transaction must be READ COMMITTED")

// rotator changes wraps, one secret per transaction.
type rotator struct {
	pool      *pgxpool.Pool
	log       *slog.Logger
	isolation pgx.TxIsoLevel
	wait      time.Duration // between passes
}

func newRotator(pool *pgxpool.Pool, log *slog.Logger) *rotator {
	return &rotator{pool: pool, log: log, isolation: pgx.ReadCommitted, wait: time.Second}
}

// ref names one secret. The zero ref is before every secret.
type ref struct{ tenant, id uuid.UUID }

// skip is a secret that a pass left for the next one, and why.
type skip struct {
	ref
	reason string
}

// The reasons to skip a secret, beside those of skipReason.
const (
	noTargetWrap = "no_wrap_under_target"
	noUsableWrap = "no_wrap_this_key_opens"
	corruptWrap  = "corrupt_wrap"
)

// tally counts what a run did.
type tally struct {
	changed int64
	skipped []skip // in the latest pass
}

func (t *tally) add(r ref, changed int64, reason string) {
	t.changed += changed
	if reason != "" {
		t.skipped = append(t.skipped, skip{r, reason})
	}
}

// rekey adds a wrap under the key to for every secret of the pair.
func (r *rotator) rekey(ctx context.Context, pair secret.Pair, opener *open.Opener, to secret.PublicKey) (int, error) {
	if err := refuseUnknownKinds(ctx, r.pool); err != nil {
		return 0, err
	}
	return r.passes(ctx, "wraps added", []slog.Attr{slog.String("pair", string(pair)), slog.String("kek_id", to.KEKID())},
		func(t *tally) error {
			for after := (ref{}); ; {
				page, err := r.rekeyPage(ctx, pair, to.KEKID(), after)
				if err != nil || len(page) == 0 {
					return err
				}
				for _, s := range page {
					after = ref{s.Tenant, s.ID}
					changed, reason, err := r.addWrap(ctx, opener, to, s)
					if err != nil {
						return err
					}
					t.add(after, changed, reason)
				}
			}
		})
}

func (r *rotator) rekeyPage(ctx context.Context, pair secret.Pair, to string, after ref) ([]secret.Sealed, error) {
	rows, err := r.pool.Query(ctx, rekeyPageSQL, kindsOf(pair), after.tenant, after.id, to, pageSize)
	if err != nil {
		return nil, fmt.Errorf("list secrets: %w", err)
	}
	defer rows.Close()
	var page []secret.Sealed
	for rows.Next() {
		var (
			s   secret.Sealed
			kek *string
			dek []byte
		)
		if err := rows.Scan(&s.Tenant, &s.ID, &s.Version, &kek, &dek); err != nil {
			return nil, fmt.Errorf("list secrets: %w", err)
		}
		if n := len(page); n == 0 || page[n-1].Tenant != s.Tenant || page[n-1].ID != s.ID {
			page = append(page, s)
		}
		if kek != nil {
			last := &page[len(page)-1]
			last.Wraps = append(last.Wraps, secret.Wrap{KEKID: *kek, DEK: dek})
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list secrets: %w", err)
	}
	return page, nil
}

// addWrap makes the wrap before the transaction, so no key work runs under the
// lock. If the secret was replaced since it was listed, the foreign key, which
// includes the version, refuses the wrap, and the next pass sees the new one.
func (r *rotator) addWrap(ctx context.Context, opener *open.Opener, to secret.PublicKey, s secret.Sealed) (int64, string, error) {
	w, err := opener.Rewrap(ctx, s, to)
	switch {
	case errors.Is(err, open.ErrKeyUnavailable):
		return 0, noUsableWrap, nil
	case errors.Is(err, open.ErrCorrupt):
		return 0, corruptWrap, nil
	case err != nil:
		return 0, "", err
	}
	return r.change(ctx, addWrapSQL, s.Tenant, s.ID, w.KEKID, s.Version, w.DEK)
}

// drop deletes the wraps under the key old of every secret that has one under
// target.
func (r *rotator) drop(ctx context.Context, old, target string) (int, error) {
	return r.passes(ctx, "wraps dropped", []slog.Attr{slog.String("old", old), slog.String("target", target)},
		func(t *tally) error {
			for after := (ref{}); ; {
				page, err := r.dropPage(ctx, old, after)
				if err != nil || len(page) == 0 {
					return err
				}
				for _, s := range page {
					after = s
					changed, reason, err := r.change(ctx, dropWrapSQL, s.tenant, s.id, old, target)
					if err != nil {
						return err
					}
					if changed == 0 && reason == "" {
						reason = noTargetWrap // or replaced since listed: the next pass tells
					}
					t.add(s, changed, reason)
				}
			}
		})
}

func (r *rotator) dropPage(ctx context.Context, old string, after ref) ([]ref, error) {
	rows, err := r.pool.Query(ctx, dropPageSQL, old, after.tenant, after.id, pageSize)
	if err != nil {
		return nil, fmt.Errorf("list wraps: %w", err)
	}
	page, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (s ref, err error) {
		return s, row.Scan(&s.tenant, &s.id)
	})
	if err != nil {
		return nil, fmt.Errorf("list wraps: %w", err)
	}
	return page, nil
}

// passes repeats pass until it skips nothing, maxPasses times at most, and logs
// the run and the secrets that the last pass skipped.
func (r *rotator) passes(ctx context.Context, done string, attrs []slog.Attr, pass func(*tally) error) (int, error) {
	var t tally
	n := 1
	for ; ; n++ {
		t.skipped = nil
		if err := pass(&t); err != nil {
			return 0, fmt.Errorf("stopped after %d changes, run it again: %w", t.changed, err)
		}
		if len(t.skipped) == 0 || n == maxPasses {
			break
		}
		select {
		case <-ctx.Done():
			return 0, fmt.Errorf("stopped after %d changes, run it again: %w", t.changed, ctx.Err())
		case <-time.After(r.wait):
		}
	}
	for _, s := range t.skipped {
		r.log.WarnContext(ctx, "secret skipped", slog.String("tenant_id", s.tenant.String()),
			slog.String("secret_id", s.id.String()), slog.String("reason", s.reason))
	}
	code, level := exitDone, slog.LevelInfo
	if len(t.skipped) > 0 {
		code, level = exitSkipped, slog.LevelWarn
	}
	r.log.LogAttrs(ctx, level, done, append(attrs, slog.Int64("changed", t.changed),
		slog.Int("skipped", len(t.skipped)), slog.Int("passes", n))...)
	return code, nil
}

// change runs one statement that changes the wraps of one secret, in a
// transaction of its own and in D11's order. It returns the rows changed, or
// why the secret is left for the next pass.
func (r *rotator) change(ctx context.Context, sql string, args ...any) (int64, string, error) {
	var changed int64
	err := pgx.BeginTxFunc(ctx, r.pool, pgx.TxOptions{IsoLevel: r.isolation}, func(tx pgx.Tx) error {
		for _, limit := range limits() {
			if _, err := tx.Exec(ctx, limit); err != nil {
				return err
			}
		}
		var isolation string
		if err := tx.QueryRow(ctx, "SELECT current_setting('transaction_isolation')").Scan(&isolation); err != nil {
			return err
		}
		if isolation != "read committed" {
			return errIsolation
		}
		// A statement of its own: the next one's snapshot must come after it.
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock($1)", wrapLock); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, sql, args...)
		changed = tag.RowsAffected()
		return err
	})
	if reason := skipReason(err); reason != "" {
		return 0, reason, nil
	}
	if err != nil {
		return 0, "", fmt.Errorf("change wraps: %w", err)
	}
	return changed, "", nil
}

// skipReason names the errors that mean a customer's request, or another run,
// has the secret (D11), and returns "" for any other.
func skipReason(err error) string {
	var pe *pgconn.PgError
	if !errors.As(err, &pe) {
		return ""
	}
	switch pe.Code {
	case "55P03":
		return "lock_timeout"
	case "40P01":
		return "deadlock"
	case "23503":
		return "replaced_or_deleted"
	}
	return ""
}

// kindsOf returns the kinds whose secrets the pair locks.
func kindsOf(pair secret.Pair) []string {
	var out []string
	for _, k := range secret.Kinds() {
		if p, _ := k.Pair(); p == pair {
			out = append(out, string(k))
		}
	}
	return out
}

type querier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// refuseUnknownKinds stops a command that is older than the database, which
// would pass over the kinds it doesn't know.
func refuseUnknownKinds(ctx context.Context, q querier) error {
	var known []string
	for _, k := range secret.Kinds() {
		known = append(known, string(k))
	}
	var n int64
	if err := q.QueryRow(ctx, unknownKindsSQL, known).Scan(&n); err != nil {
		return fmt.Errorf("check kinds: %w", err)
	}
	if n > 0 {
		return fmt.Errorf("%d secrets are of a kind this nava-secrets doesn't know: use the one of the installed release", n)
	}
	return nil
}
