package pipeline

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/audit"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/jsondiff"
	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
	"github.com/Navaladi2019/TicketingSystem/internal/records/store"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// Comments and links (S12, D-3-22 to D-3-25). Neither changes the record: no
// version bump, no If-Match, no record.changed event. Each writes its row and
// exactly one audit entry in the caller's transaction.

// Visibility is who may see a comment.
type Visibility string

// The visibilities of a comment (D-3-22).
const (
	// VisibilityPublic is a comment everyone who reads the record sees.
	VisibilityPublic Visibility = "public"
	// VisibilityInternal is a work note: only a caller holding the internal
	// op sees or adds one.
	VisibilityInternal Visibility = "internal"
)

// LinkTypeRelatesTo is the one link type of S12.
const LinkTypeRelatesTo = "relates_to"

// MaxCommentBody is the longest comment body, in characters (comments CHECK).
const MaxCommentBody = 65536

// Comment is a stored comment as AddComment and the reads return it.
type Comment = store.Comment

// Link is a stored record link.
type Link = store.Link

// CommentPos is a comment page's keyset position.
type CommentPos = store.CommentPos

// MaxLinks bounds ListLinks.
const MaxLinks = store.MaxLinks

// ErrLinkTargetNotFound means the link's target is missing, unreadable to the
// caller, of another entity type than named, or another tenant's: the cases
// are not told apart.
var ErrLinkTargetNotFound = errors.New("pipeline: link target not found")

// ErrLinkExists means the two records are already linked with this type, in
// either direction (reverse duplicates included).
type ErrLinkExists struct {
	SourceID, TargetID uuid.UUID
}

func (e *ErrLinkExists) Error() string {
	return "pipeline: link exists between " + e.SourceID.String() + " and " + e.TargetID.String()
}

// CommentCommand is one AddComment.
type CommentCommand struct {
	EntityKey  string
	RecordID   uuid.UUID
	Visibility Visibility
	Body       string
	Actor      identity.Principal
	Source     Source
}

// LinkCommand is one AddLink.
type LinkCommand struct {
	EntityKey       string
	SourceID        uuid.UUID
	TargetID        uuid.UUID
	TargetEntityKey string
	LinkType        string
	Actor           identity.Principal
	Source          Source
}

// AddComment writes a comment or work note on a record, with its one audit
// entry, in tx. The order is: actor and tenant, the record exists and the
// actor reads it (else authz.ErrNotVisible, the handler's 404), the op
// (a work note needs internal: authz.ErrForbidden), validation
// (*ErrValidation), the INSERT, the audit entry (D-3-23, D-3-24). Only
// SourceUser is accepted in S12.
func (p *Pipeline) AddComment(ctx context.Context, tx pgx.Tx, cmd CommentCommand) (Comment, error) {
	tenant, rec, row, err := p.readableRecord(ctx, tx, cmd.Actor, cmd.Source, cmd.EntityKey, cmd.RecordID)
	if err != nil {
		return Comment{}, err
	}
	switch cmd.Visibility {
	case VisibilityPublic:
	case VisibilityInternal:
		if err := p.canInternal(ctx, tx, cmd.Actor, rec.EntityKey, row); err != nil {
			return Comment{}, err
		}
	}
	var fields []metadata.FieldError
	if cmd.Visibility != VisibilityPublic && cmd.Visibility != VisibilityInternal {
		fields = append(fields, metadata.FieldError{Path: "/visibility", Code: "invalid"})
	}
	if n := utf8.RuneCountInString(cmd.Body); n < 1 || n > MaxCommentBody {
		fields = append(fields, metadata.FieldError{Path: "/body", Code: "length"})
	}
	if len(fields) > 0 {
		return Comment{}, &ErrValidation{Fields: fields}
	}
	id, err := uuid.NewV7()
	if err != nil {
		return Comment{}, fmt.Errorf("pipeline: new comment id: %w", err)
	}
	c := Comment{TenantID: tenant, ID: id, RecordID: rec.ID, Visibility: string(cmd.Visibility), Body: cmd.Body, AuthorID: cmd.Actor.PrincipalID}
	if err := store.InsertComment(ctx, tx, &c); err != nil {
		return Comment{}, err
	}
	diff, err := newObjectDiff(map[string]any{"record_id": c.RecordID.String(), "visibility": c.Visibility, "body": c.Body})
	if err != nil {
		return Comment{}, err
	}
	if err := appendEntry(ctx, tx, cmd.Actor, cmd.Source, rec, audit.SubjectComment, c.ID, diff); err != nil {
		return Comment{}, err
	}
	return c, nil
}

// AddLink writes a link from the source record to the target, with its one
// audit entry, in tx. The order is: actor and tenant, the source exists and is
// readable (authz.ErrNotVisible), write on the source (authz.ErrForbidden),
// validation (*ErrValidation: self link, unknown type), the target exists, is
// of the named type and is readable (else ErrLinkTargetNotFound, the same for
// every cause), a duplicate in either direction (*ErrLinkExists), the INSERT,
// the audit entry.
func (p *Pipeline) AddLink(ctx context.Context, tx pgx.Tx, cmd LinkCommand) (Link, error) {
	tenant, src, srcRow, err := p.readableRecord(ctx, tx, cmd.Actor, cmd.Source, cmd.EntityKey, cmd.SourceID)
	if err != nil {
		return Link{}, err
	}
	if err := p.authz.CanWrite(ctx, tx, cmd.Actor, src.EntityKey, &srcRow, &srcRow); err != nil {
		return Link{}, err
	}
	var fields []metadata.FieldError
	if cmd.TargetID == cmd.SourceID {
		fields = append(fields, metadata.FieldError{Path: "/target_id", Code: "self_link"})
	}
	if cmd.LinkType != LinkTypeRelatesTo {
		fields = append(fields, metadata.FieldError{Path: "/link_type", Code: "invalid"})
	}
	if len(fields) > 0 {
		return Link{}, &ErrValidation{Fields: fields}
	}
	tgt, err := store.Get(ctx, tx, tenant, cmd.TargetID)
	switch {
	case errors.Is(err, store.ErrNotFound):
		return Link{}, ErrLinkTargetNotFound
	case err != nil:
		return Link{}, fmt.Errorf("pipeline: read link target: %w", err)
	case tgt.EntityKey != cmd.TargetEntityKey:
		return Link{}, ErrLinkTargetNotFound
	}
	tgtRow, err := RowOf(ctx, tx, cmd.Actor, tgt)
	if err != nil {
		return Link{}, err
	}
	switch err := p.authz.CanRead(ctx, tx, cmd.Actor, tgt.EntityKey, tgtRow); {
	case errors.Is(err, authz.ErrNotVisible):
		return Link{}, ErrLinkTargetNotFound
	case err != nil:
		return Link{}, fmt.Errorf("pipeline: %w", err)
	}
	id, err := uuid.NewV7()
	if err != nil {
		return Link{}, fmt.Errorf("pipeline: new link id: %w", err)
	}
	l := Link{TenantID: tenant, ID: id, SourceID: src.ID, TargetID: tgt.ID, LinkType: cmd.LinkType, CreatedBy: cmd.Actor.PrincipalID}
	if err := store.InsertLink(ctx, tx, &l); err != nil {
		if errors.Is(err, store.ErrLinkExists) {
			return Link{}, &ErrLinkExists{SourceID: l.SourceID, TargetID: l.TargetID}
		}
		return Link{}, err
	}
	diff, err := newObjectDiff(map[string]any{"source_record_id": l.SourceID.String(), "target_record_id": l.TargetID.String(), "link_type": l.LinkType})
	if err != nil {
		return Link{}, err
	}
	if err := appendEntry(ctx, tx, cmd.Actor, cmd.Source, src, audit.SubjectRecordLink, l.ID, diff); err != nil {
		return Link{}, err
	}
	return l, nil
}

// readableRecord is the start of both entry points: the user source, the
// actor's tenant, and a record of the named type the actor may read. A missing
// record, another type's and an unreadable one are all authz.ErrNotVisible.
func (p *Pipeline) readableRecord(ctx context.Context, tx pgx.Tx, actor identity.Principal, src Source, entityKey string, id uuid.UUID) (uuid.UUID, *store.Record, authz.Row, error) {
	if src != SourceUser {
		return uuid.Nil, nil, authz.Row{}, fmt.Errorf("%w: comments and links take source user", ErrInvalidCommand)
	}
	if actor.PrincipalID == uuid.Nil || id == uuid.Nil || entityKey == "" {
		return uuid.Nil, nil, authz.Row{}, ErrInvalidCommand
	}
	tenant, err := tenancy.TenantOf(ctx, tx)
	if errors.Is(err, tenancy.ErrNoTenant) {
		return uuid.Nil, nil, authz.Row{}, fmt.Errorf("%w: %w", ErrInvalidCommand, err)
	}
	if err != nil {
		return uuid.Nil, nil, authz.Row{}, fmt.Errorf("pipeline: %w", err)
	}
	if actor.TenantID != tenant {
		return uuid.Nil, nil, authz.Row{}, authz.ErrForbidden
	}
	rec, err := store.Get(ctx, tx, tenant, id)
	switch {
	case errors.Is(err, store.ErrNotFound):
		return uuid.Nil, nil, authz.Row{}, authz.ErrNotVisible
	case err != nil:
		return uuid.Nil, nil, authz.Row{}, fmt.Errorf("pipeline: %w", err)
	case rec.EntityKey != entityKey:
		return uuid.Nil, nil, authz.Row{}, authz.ErrNotVisible
	}
	row, err := RowOf(ctx, tx, actor, rec)
	if err != nil {
		return uuid.Nil, nil, authz.Row{}, err
	}
	if err := p.authz.CanRead(ctx, tx, actor, rec.EntityKey, row); err != nil {
		if errors.Is(err, authz.ErrNotVisible) {
			return uuid.Nil, nil, authz.Row{}, authz.ErrNotVisible
		}
		return uuid.Nil, nil, authz.Row{}, fmt.Errorf("pipeline: %w", err)
	}
	return tenant, rec, row, nil
}

// canInternal reports whether actor holds the internal op on the record
// (D-3-22): nil, authz.ErrForbidden, or an error when it could not decide.
// An authorizer that cannot check it grants nothing (fail closed).
func (p *Pipeline) canInternal(ctx context.Context, tx pgx.Tx, actor identity.Principal, entity string, row authz.Row) error {
	ic, ok := p.authz.(authz.InternalChecker)
	if !ok {
		return authz.ErrForbidden
	}
	err := ic.CanInternal(ctx, tx, actor, entity, row)
	if err != nil && !errors.Is(err, authz.ErrForbidden) {
		return fmt.Errorf("pipeline: %w", err)
	}
	return err
}

// CanInternal is canInternal for the read handlers: does p hold the internal
// op on rec, so work notes are listed for it?
func (p *Pipeline) CanInternal(ctx context.Context, tx pgx.Tx, actor identity.Principal, rec *Record, row authz.Row) (bool, error) {
	err := p.canInternal(ctx, tx, actor, rec.EntityKey, row)
	if errors.Is(err, authz.ErrForbidden) {
		return false, nil
	}
	return err == nil, err
}

// newObjectDiff is the diff of a create of the object v: one add at path "",
// as the record create entry has (jsondiff.Diff with a nil before).
func newObjectDiff(v map[string]any) ([]byte, error) {
	after, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("pipeline: encode audit diff: %w", err)
	}
	diff, err := jsondiff.Diff(nil, after)
	if err != nil {
		return nil, fmt.Errorf("pipeline: audit diff: %w", err)
	}
	return diff, nil
}

// appendEntry writes the one audit entry of a comment or link (D-3-24):
// domain record, action create, the record's definition, no versions.
func appendEntry(ctx context.Context, tx pgx.Tx, actorP identity.Principal, src Source, rec *store.Record, subject audit.SubjectType, id uuid.UUID, diff []byte) error {
	defID := rec.EntityDefinitionID
	_, err := audit.Append(ctx, tx, audit.Entry{
		Domain:             audit.DomainRecord,
		Action:             audit.ActionCreate,
		SubjectType:        subject,
		SubjectID:          id,
		EntityDefinitionID: &defID,
		Actor:              actor(actorP.PrincipalID, src),
		Source:             audit.Source(src),
		RequestID:          requestID(ctx),
		Diff:               diff,
	})
	if err != nil {
		return mapAppendError(err)
	}
	return nil
}

// ListComments reads a page of the record's comments, oldest first; work notes only with includeInternal.
func ListComments(ctx context.Context, tx pgx.Tx, tenantID, recordID uuid.UUID, includeInternal bool, after *CommentPos, limit int) ([]Comment, error) {
	out, err := store.ListComments(ctx, tx, tenantID, recordID, includeInternal, after, limit)
	if err != nil {
		return nil, fmt.Errorf("pipeline: %w", err)
	}
	return out, nil
}

// ListLinks reads the links with the record at either end. The caller drops
// those whose other end it may not read (D-3-23).
func ListLinks(ctx context.Context, tx pgx.Tx, tenantID, recordID uuid.UUID) ([]Link, error) {
	out, err := store.ListLinks(ctx, tx, tenantID, recordID)
	if err != nil {
		return nil, fmt.Errorf("pipeline: %w", err)
	}
	return out, nil
}

// CommentIDs is the ids of the record's comments the caller may see, capped.
func CommentIDs(ctx context.Context, tx pgx.Tx, tenantID, recordID uuid.UUID, includeInternal bool, limit int) ([]uuid.UUID, error) {
	out, err := store.CommentIDs(ctx, tx, tenantID, recordID, includeInternal, limit)
	if err != nil {
		return nil, fmt.Errorf("pipeline: %w", err)
	}
	return out, nil
}

// LinkIDs is the ids of links whose other end the caller can read.
func LinkIDs(links []Link, recordID uuid.UUID, readable map[uuid.UUID]bool) []uuid.UUID {
	return store.LinkIDs(links, recordID, readable)
}
