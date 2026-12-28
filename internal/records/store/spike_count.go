package store

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// SpikeCount is the count List runs for q, alone, so the harness can time it
// apart from the page (TICK-1919): the same countInto, budget and savepoint.
func SpikeCount(ctx context.Context, tx pgx.Tx, q ListQuery) (*ListPage, error) {
	page := &ListPage{}
	return page, countInto(ctx, tx, q, page)
}
