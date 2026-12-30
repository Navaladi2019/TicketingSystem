package main

import (
	"context"
	"fmt"
	"log/slog"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Navaladi2019/TicketingSystem/internal/secret"
)

// The findings of status (RFC-049 §4).
const (
	findingNoWrap        = "no_wrap"          // nobody can open the secret; the customer must enter it again
	findingNotRekeyed    = "no_expected_wrap" // it has wraps, but none under its pair's expected key
	findingWrongPair     = "wrong_pair"       // a wrap that the service needing the secret can't open
	findingUnexpectedKey = "unexpected_key"   // a wrap under a key that --expect doesn't name
)

func findings() []string {
	return []string{findingNoWrap, findingNotRekeyed, findingWrongPair, findingUnexpectedKey}
}

const (
	kekCountsSQL = `SELECT kek_id, count(*) FROM tenant_secret_key GROUP BY kek_id`

	// findingsSQL takes the inbound kinds, the expected inbound and outbound key
	// ("" for none) and all expected keys. The first two findings count
	// secrets, the other two wraps.
	findingsSQL = `WITH s AS (
	SELECT tenant_id, id, kind, CASE WHEN kind = ANY($1::text[]) THEN 'inbound' ELSE 'outbound' END AS pair,
		CASE WHEN kind = ANY($1::text[]) THEN $2::text ELSE $3::text END AS expected
	FROM tenant_secret
), k AS (
	SELECT s.*, w.kek_id FROM s JOIN tenant_secret_key w ON w.tenant_id = s.tenant_id AND w.secret_id = s.id
), f AS (
	SELECT 'no_wrap' AS finding, tenant_id, kind FROM s
	WHERE NOT EXISTS (SELECT 1 FROM tenant_secret_key w WHERE w.tenant_id = s.tenant_id AND w.secret_id = s.id)
	UNION ALL
	SELECT 'no_expected_wrap', tenant_id, kind FROM s
	WHERE expected <> ''
	  AND EXISTS (SELECT 1 FROM tenant_secret_key w WHERE w.tenant_id = s.tenant_id AND w.secret_id = s.id)
	  AND NOT EXISTS (SELECT 1 FROM tenant_secret_key w WHERE w.tenant_id = s.tenant_id AND w.secret_id = s.id AND w.kek_id = s.expected)
	UNION ALL
	SELECT 'wrong_pair', tenant_id, kind FROM k WHERE split_part(kek_id, ':', 1) <> pair
	UNION ALL
	SELECT 'unexpected_key', tenant_id, kind FROM k WHERE kek_id <> ALL($4::text[])
)
SELECT finding, tenant_id, kind, count(*) FROM f GROUP BY finding, tenant_id, kind ORDER BY finding, tenant_id, kind`
)

// finding is how often one was found for one tenant and kind.
type finding struct {
	name   string
	tenant uuid.UUID
	kind   string
	count  int64
}

// report logs the wraps per key and the findings, all from one snapshot.
func report(ctx context.Context, pool *pgxpool.Pool, log *slog.Logger, expected map[secret.Pair]string, byTenant bool) (int, error) {
	counts := map[string]int64{}
	var ids []string
	for _, id := range expected {
		counts[id] = 0 // listed even without a wrap
		ids = append(ids, id)
	}
	var found []finding
	err := pgx.BeginTxFunc(ctx, pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		if err := refuseUnknownKinds(ctx, tx); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, kekCountsSQL)
		if err != nil {
			return err
		}
		var id string
		var n int64
		if _, err := pgx.ForEachRow(rows, []any{&id, &n}, func() error { counts[id] = n; return nil }); err != nil {
			return err
		}
		rows, err = tx.Query(ctx, findingsSQL, kindsOf(secret.PairInbound),
			expected[secret.PairInbound], expected[secret.PairOutbound], ids)
		if err != nil {
			return err
		}
		found, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (f finding, err error) {
			return f, row.Scan(&f.name, &f.tenant, &f.kind, &f.count)
		})
		return err
	})
	if err != nil {
		return 0, fmt.Errorf("status: %w", err)
	}

	for _, id := range sortedKeys(counts) {
		log.InfoContext(ctx, "wraps", slog.String("kek_id", id), slog.Int64("count", counts[id]),
			slog.Bool("expected", slices.Contains(ids, id)))
	}
	totals := map[string]int64{}
	for _, f := range found {
		totals[f.name] += f.count
		if byTenant {
			log.WarnContext(ctx, "finding by tenant", slog.String("finding", f.name), slog.String("tenant_id", f.tenant.String()),
				slog.String("kind", f.kind), slog.Int64("count", f.count))
		}
	}
	for _, name := range findings() {
		level := slog.LevelInfo
		if totals[name] > 0 {
			level = slog.LevelWarn
		}
		log.LogAttrs(ctx, level, "finding", slog.String("finding", name), slog.Int64("count", totals[name]))
	}
	if len(found) > 0 {
		return exitFinding, nil
	}
	return exitDone, nil
}

func sortedKeys(m map[string]int64) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}
