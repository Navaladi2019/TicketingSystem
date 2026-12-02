//go:build integration

package store_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/records/store"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// Every comment and link statement reports a statement that cannot run as an
// error of its own, and never as "not found" or an empty page (S12, TICK-905).
func TestCommentAndLinkStatementsReportAFailedStatement(t *testing.T) {
	e := migrated(t)
	tenant, record := uuid.New(), uuid.New()
	for name, call := range map[string]func(context.Context, pgx.Tx) error{
		"InsertComment": func(ctx context.Context, tx pgx.Tx) error {
			return store.InsertComment(ctx, tx, &store.Comment{TenantID: tenant, ID: uuid.New(), RecordID: record, Visibility: "public", Body: "x", AuthorID: uuid.New()})
		},
		"ListComments": func(ctx context.Context, tx pgx.Tx) error {
			_, err := store.ListComments(ctx, tx, tenant, record, true, &store.CommentPos{ID: uuid.New()}, 10)
			return err
		},
		"CommentIDs": func(ctx context.Context, tx pgx.Tx) error {
			_, err := store.CommentIDs(ctx, tx, tenant, record, false, 10)
			return err
		},
		"LinkBetween": func(ctx context.Context, tx pgx.Tx) error {
			_, err := store.LinkBetween(ctx, tx, tenant, record, uuid.New(), "relates_to")
			return err
		},
		"InsertLink": func(ctx context.Context, tx pgx.Tx) error {
			return store.InsertLink(ctx, tx, &store.Link{TenantID: tenant, ID: uuid.New(), SourceID: record, TargetID: uuid.New(), LinkType: "relates_to", CreatedBy: uuid.New()})
		},
		"ListLinks": func(ctx context.Context, tx pgx.Tx) error {
			_, err := store.ListLinks(ctx, tx, tenant, record, nil, 10)
			return err
		},
	} {
		var got error
		// The transaction is the failed statement's: its own error is expected.
		_ = tenancy.InTenantTx(context.Background(), e.app, tenant, func(tx pgx.Tx) error {
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			got = call(ctx, tx)
			return got
		})
		if got == nil {
			t.Errorf("%s on a cancelled context returned no error", name)
		}
		if errors.Is(got, store.ErrNotFound) {
			t.Errorf("%s reported a failed statement as not found", name)
		}
	}
}
