//go:build integration

package store_test

import (
	"context"
	"errors"
	"testing"
	"time"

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

// Paging ListLinks by its keyset position returns exactly what one read of
// the whole list does: no link twice, none missing, with links that share a
// created_at ordered by id (TICK-1243).
func TestListLinksPagesLikeOneRead(t *testing.T) {
	e := migrated(t)
	ctx := context.Background()
	tenant, record := uuid.New(), uuid.New()
	// Seed as the superuser with the foreign keys and audit triggers off: this
	// test is about the statement's order and cursor, not about writes.
	if _, err := e.super.Exec(ctx, "SET session_replication_role = replica"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = e.super.Exec(context.Background(), "SET session_replication_role = DEFAULT") })
	base := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	// Five links at either end of the record; the second and third share a
	// created_at, as do the fourth and fifth's neighbours by id order.
	stamps := []time.Duration{0, time.Second, time.Second, 2 * time.Second, 3 * time.Second}
	for i, d := range stamps {
		src, dst := record, uuid.New()
		if i%2 == 1 {
			src, dst = dst, record
		}
		if _, err := e.super.Exec(ctx, `INSERT INTO record_links (tenant_id, id, source_record_id, target_record_id, link_type, created_by, created_at)
VALUES ($1, $2, $3, $4, 'relates_to', $5, $6)`, tenant, uuid.New(), src, dst, uuid.New(), base.Add(d)); err != nil {
			t.Fatal(err)
		}
	}
	read := func(after *store.LinkPos, limit int) []store.Link {
		t.Helper()
		var out []store.Link
		if err := tenancy.InTenantTx(ctx, e.app, tenant, func(tx pgx.Tx) error {
			var err error
			out, err = store.ListLinks(ctx, tx, tenant, record, after, limit)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return out
	}
	all := read(nil, 10)
	if len(all) != len(stamps) {
		t.Fatalf("one read = %d links, want %d", len(all), len(stamps))
	}
	var paged []store.Link
	var after *store.LinkPos
	for {
		page := read(after, 2)
		paged = append(paged, page...)
		if len(page) < 2 {
			break
		}
		last := page[len(page)-1]
		after = &store.LinkPos{At: last.CreatedAt, ID: last.ID}
	}
	if len(paged) != len(all) {
		t.Fatalf("paged read = %d links, one read = %d", len(paged), len(all))
	}
	for i := range all {
		if paged[i].ID != all[i].ID {
			t.Errorf("link %d: paged %s, one read %s", i, paged[i].ID, all[i].ID)
		}
	}
}
