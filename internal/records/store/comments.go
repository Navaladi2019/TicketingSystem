package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// ErrLinkExists means the two records are already linked with this type, in
// either direction. It is returned without a write when the check finds the
// link, and after the unique index refused a racing insert (23505), which
// aborts the caller's transaction.
var ErrLinkExists = errors.New("records/store: link exists")

// The visibilities of a comment (comments.visibility).
const (
	VisibilityPublic   = "public"
	VisibilityInternal = "internal"
)

// MaxLinks bounds ListLinks; a record has far fewer in practice.
const MaxLinks = 1000

// Comment is one comments row (S12, D-3-24): insert-only.
type Comment struct {
	TenantID   uuid.UUID
	ID         uuid.UUID
	RecordID   uuid.UUID
	Visibility string
	Body       string
	AuthorID   uuid.UUID
	CreatedAt  time.Time
}

// Link is one record_links row (S12, D-3-24): insert-only. The link is one
// row for both directions; SourceID is the record it was made from.
type Link struct {
	TenantID  uuid.UUID
	ID        uuid.UUID
	SourceID  uuid.UUID
	TargetID  uuid.UUID
	LinkType  string
	CreatedBy uuid.UUID
	CreatedAt time.Time
}

// CommentPos is the keyset position of a comment page: the (created_at, id)
// of its last row.
type CommentPos struct {
	At time.Time
	ID uuid.UUID
}

// InsertComment writes c and sets its CreatedAt from the database.
func InsertComment(ctx context.Context, tx pgx.Tx, c *Comment) error {
	err := tx.QueryRow(ctx, `INSERT INTO comments (tenant_id, id, record_id, visibility, body, author_id)
VALUES ($1, $2, $3, $4, $5, $6) RETURNING created_at`,
		c.TenantID, c.ID, c.RecordID, c.Visibility, c.Body, c.AuthorID).Scan(&c.CreatedAt)
	if err != nil {
		return fmt.Errorf("records/store: insert comment: %w", err)
	}
	return nil
}

// ListComments returns up to limit comments of the record, oldest first by
// (created_at, id), after the position when it is not nil. Work notes are
// included only when includeInternal is set (D-3-23); the filter is part of
// the statement, so a caller cannot forget it.
func ListComments(ctx context.Context, tx pgx.Tx, tenantID, recordID uuid.UUID, includeInternal bool, after *CommentPos, limit int) ([]Comment, error) {
	var (
		afterAt *time.Time
		afterID *uuid.UUID
	)
	if after != nil {
		afterAt, afterID = &after.At, &after.ID
	}
	rows, err := tx.Query(ctx, `SELECT tenant_id, id, record_id, visibility, body, author_id, created_at
FROM comments
WHERE tenant_id = $1 AND record_id = $2
  AND ($3::boolean OR visibility = 'public')
  AND ($4::uuid IS NULL OR (created_at, id) > ($5::timestamptz, $4::uuid))
ORDER BY created_at, id
LIMIT $6`, tenantID, recordID, includeInternal, afterID, afterAt, limit)
	if err != nil {
		return nil, fmt.Errorf("records/store: list comments: %w", err)
	}
	defer rows.Close()
	var out []Comment
	for rows.Next() {
		var c Comment
		if err := rows.Scan(&c.TenantID, &c.ID, &c.RecordID, &c.Visibility, &c.Body, &c.AuthorID, &c.CreatedAt); err != nil {
			return nil, fmt.Errorf("records/store: scan comment: %w", err)
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("records/store: list comments: %w", err)
	}
	return out, nil
}

// CommentIDs returns up to limit ids of the record's comments the caller may
// see (work notes only with includeInternal), for the history read: the audit
// reader's role cannot read comments, so the caller names the subjects.
func CommentIDs(ctx context.Context, tx pgx.Tx, tenantID, recordID uuid.UUID, includeInternal bool, limit int) ([]uuid.UUID, error) {
	rows, err := tx.Query(ctx, `SELECT id FROM comments
WHERE tenant_id = $1 AND record_id = $2 AND ($3::boolean OR visibility = 'public')
ORDER BY created_at, id LIMIT $4`, tenantID, recordID, includeInternal, limit)
	if err != nil {
		return nil, fmt.Errorf("records/store: list comment ids: %w", err)
	}
	defer rows.Close()
	var out []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("records/store: scan comment id: %w", err)
		}
		out = append(out, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("records/store: list comment ids: %w", err)
	}
	return out, nil
}

// LinkBetween returns the link of a and b with the type, in either direction,
// or ErrNotFound.
func LinkBetween(ctx context.Context, tx pgx.Tx, tenantID, a, b uuid.UUID, linkType string) (*Link, error) {
	l, err := scanLink(tx.QueryRow(ctx, linkSelect+` WHERE tenant_id = $1 AND link_type = $4
  AND ((source_record_id = $2 AND target_record_id = $3) OR (source_record_id = $3 AND target_record_id = $2))`,
		tenantID, a, b, linkType))
	return l, err
}

// InsertLink writes l and sets its CreatedAt. An existing link between the
// two records, in either direction, is ErrLinkExists.
func InsertLink(ctx context.Context, tx pgx.Tx, l *Link) error {
	switch _, err := LinkBetween(ctx, tx, l.TenantID, l.SourceID, l.TargetID, l.LinkType); {
	case err == nil:
		return ErrLinkExists
	case !errors.Is(err, ErrNotFound):
		return err
	}
	err := tx.QueryRow(ctx, `INSERT INTO record_links (tenant_id, id, source_record_id, target_record_id, link_type, created_by)
VALUES ($1, $2, $3, $4, $5, $6) RETURNING created_at`,
		l.TenantID, l.ID, l.SourceID, l.TargetID, l.LinkType, l.CreatedBy).Scan(&l.CreatedAt)
	if pe, ok := errors.AsType[*pgconn.PgError](err); ok && pe.Code == "23505" {
		return ErrLinkExists
	}
	if err != nil {
		return fmt.Errorf("records/store: insert link: %w", err)
	}
	return nil
}

const linkSelect = `SELECT tenant_id, id, source_record_id, target_record_id, link_type, created_by, created_at FROM record_links`

func scanLink(row pgx.Row) (*Link, error) {
	var l Link
	err := row.Scan(&l.TenantID, &l.ID, &l.SourceID, &l.TargetID, &l.LinkType, &l.CreatedBy, &l.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("records/store: read link: %w", err)
	}
	return &l, nil
}

// ListLinks returns the links that have the record at either end, oldest
// first, at most MaxLinks. The caller drops the links whose other end it may
// not read (D-3-23).
func ListLinks(ctx context.Context, tx pgx.Tx, tenantID, recordID uuid.UUID) ([]Link, error) {
	rows, err := tx.Query(ctx, linkSelect+` WHERE tenant_id = $1 AND (source_record_id = $2 OR target_record_id = $2)
ORDER BY created_at, id LIMIT $3`, tenantID, recordID, MaxLinks)
	if err != nil {
		return nil, fmt.Errorf("records/store: list links: %w", err)
	}
	defer rows.Close()
	var out []Link
	for rows.Next() {
		l, err := scanLink(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *l)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("records/store: list links: %w", err)
	}
	return out, nil
}

// LinkIDs returns the ids of the links whose other end is in readable, for
// the history read.
func LinkIDs(links []Link, recordID uuid.UUID, readable map[uuid.UUID]bool) []uuid.UUID {
	var out []uuid.UUID
	for _, l := range links {
		other := l.TargetID
		if other == recordID {
			other = l.SourceID
		}
		if readable[other] {
			out = append(out, l.ID)
		}
	}
	return out
}
