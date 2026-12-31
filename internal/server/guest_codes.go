package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/netip"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Navaladi2019/TicketingSystem/api"
	"github.com/Navaladi2019/TicketingSystem/internal/entitytypes"
	"github.com/Navaladi2019/TicketingSystem/internal/externalaccess"
	"github.com/Navaladi2019/TicketingSystem/internal/guestcode"
	"github.com/Navaladi2019/TicketingSystem/internal/guestticket"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/idempotency"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/portalsession"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/ratelimit"
	"github.com/Navaladi2019/TicketingSystem/internal/records/pipeline"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// The three operations on a guest's code (TICK-1726, ADR-017-E1 E1-5,
// ADR-017-E2 E2-2, ADR-017-E4 E4-4): staff replace or cancel it, and a person
// with an account claims the ticket it opens. No answer that is stored, no log
// line and no audit entry holds a code.

// claimGuestPattern is claimGuestTicket's route, which claims its idempotency
// key in its own transaction, so that a refused claim stores nothing.
const claimGuestPattern = "POST " + baseURL + "/api/v1/guest-tickets:claim"

// Claims an hour, right or wrong, per replica. Like the limits on lookups
// (internal/portal), they keep a code from being guessed.
const (
	networkClaimsPerHour = 10
	tenantClaimsPerHour  = 1000
)

// guestCodes is what the operations need beyond handlers: the key a code is
// hashed with, and the limits on claims.
type guestCodes struct {
	key      guestcode.Key
	networks *ratelimit.Window[netip.Prefix]
	tenants  *ratelimit.Window[uuid.UUID]
}

func newGuestCodes(o options) *guestCodes {
	return &guestCodes{
		key:      o.portal.CodeKey,
		networks: ratelimit.NewWindow[netip.Prefix](networkClaimsPerHour, time.Hour, o.clock),
		tenants:  ratelimit.NewWindow[uuid.UUID](tenantClaimsPerHour, time.Hour, o.clock),
	}
}

type guestCodesKey struct{}

// handler gives next's requests g.
func (g *guestCodes) handler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		inner := r.WithContext(context.WithValue(r.Context(), guestCodesKey{}, g))
		// httpobs reads the route from r, not from the copy. Deferred, so a
		// panic keeps it too.
		defer func() { r.Pattern = inner.Pattern }()
		next.ServeHTTP(w, inner)
	})
}

// guestCodesOf is the request's guestCodes. ok is false when this installation
// has no portal addresses, so no guest can exist.
func guestCodesOf(ctx context.Context) (g *guestCodes, ok bool) {
	g, ok = ctx.Value(guestCodesKey{}).(*guestCodes)
	return g, ok && !g.key.IsZero()
}

// take counts one claim, or refuses it over a limit. A claim the tenant's
// limit refuses does not count against its network.
func (g *guestCodes) take(network netip.Prefix, tenant uuid.UUID) error {
	d, undo := g.networks.Take(network)
	if d.Allowed {
		if d, _ = g.tenants.Take(tenant); !d.Allowed {
			undo()
		}
	}
	if !d.Allowed {
		return &problemError{problem.RateLimited, nil, &tooManyTicketsError{d.RetryAfter}}
	}
	return nil
}

// ReissueGuestCode serves POST /api/v1/records/{entity}/{id}/guest-code.
func (h *handlers) ReissueGuestCode(ctx context.Context, req api.ReissueGuestCodeRequestObject) (api.ReissueGuestCodeResponseObject, error) {
	code := guestcode.New()
	err := h.changeGuestCode(ctx, req.Entity, req.Id, code, externalaccess.CodeReplaced, func(tx pgx.Tx) error {
		// The stored answer is not the one the caller gets: a replay must not
		// show the code, so it is told that the code was given once.
		return idempotency.CompleteInTx(ctx, tx, h.codeAlreadyIssued(ctx))
	})
	switch {
	case errors.Is(err, pipeline.ErrNotFound):
		return h.notFound(ctx), nil
	case err != nil:
		return nil, err
	}
	return api.ReissueGuestCode201JSONResponse{Code: code}, nil
}

// RevokeGuestCode serves POST /api/v1/records/{entity}/{id}/guest-code/revoke.
// It gives the guest a random code that nobody is told, so staff can still
// replace it.
func (h *handlers) RevokeGuestCode(ctx context.Context, req api.RevokeGuestCodeRequestObject) (api.RevokeGuestCodeResponseObject, error) {
	resp := api.RevokeGuestCode204Response{}
	err := h.changeGuestCode(ctx, req.Entity, req.Id, guestcode.New(), externalaccess.CodeRevoked, func(tx pgx.Tx) error {
		return idempotency.CompleteInTx(ctx, tx, resp.VisitRevokeGuestCodeResponse)
	})
	switch {
	case errors.Is(err, pipeline.ErrNotFound):
		return h.notFound(ctx), nil
	case err != nil:
		return nil, err
	}
	return resp, nil
}

// changeGuestCode gives the guest who raised the ticket the code, for a caller
// who may write the ticket, and runs complete last in the same transaction.
// The error is pipeline.ErrNotFound for a ticket the caller may not know of.
func (h *handlers) changeGuestCode(ctx context.Context, entity, rawID, code, what string, complete func(pgx.Tx) error) error {
	p, ok := identity.FromContext(ctx)
	if !ok || p.PrincipalID == uuid.Nil {
		return errNoPrincipal
	}
	g, ok := guestCodesOf(ctx)
	if !ok || h.pool == nil || h.acl == nil {
		return notImplemented()
	}
	id, err := uuid.Parse(rawID)
	if impossibleKey(entity) || err != nil {
		return pipeline.ErrNotFound
	}
	err = tenancy.InTenantTx(ctx, h.pool, p.TenantID, func(tx pgx.Tx) error {
		rec, err := h.writableRecord(ctx, tx, p, entity, id)
		if err != nil {
			return err
		}
		notAGuests := &problemError{problem.NotAGuestTicket, nil, errors.New("not the ticket of a guest")}
		if rec.RequesterID == nil || rec.CreatedBy == nil || *rec.RequesterID != *rec.CreatedBy {
			return notAGuests
		}
		guest := *rec.RequesterID
		// The code changes first, because that locks the guest's identity: a
		// claim that is under way ends before the checks below.
		changed, err := externalaccess.SetGuestCode(ctx, tx, p.TenantID, p.PrincipalID, guest, g.key.Subject(p.TenantID, code), what)
		if err != nil {
			return err
		}
		if !changed {
			return notAGuests
		}
		if what == externalaccess.CodeReplaced {
			// A code nobody could use is refused; a cancel is always allowed.
			settings, err := externalaccess.Load(ctx, tx)
			if err != nil {
				return err
			}
			t, live, err := guestticket.Find(ctx, tx, guest, settings.ExposedTypes())
			if err != nil {
				return err
			}
			if !live || t.ID != rec.ID {
				return &problemError{problem.GuestTicketClosed, nil, errors.New("the guest's ticket is closed or not shown to outside users")}
			}
		}
		return complete(tx)
	})
	if errors.Is(err, entitytypes.ErrNotFound) {
		return pipeline.ErrNotFound
	}
	if err != nil {
		return h.recordError(ctx, err, nil, "")
	}
	h.log.InfoContext(ctx, "guest code "+what, slog.String("tenant_id", p.TenantID.String()), slog.String("record_id", id.String()))
	return nil
}

// writableRecord reads the record for a caller who may read and write it: any
// write rule that matches the record is enough, whatever fields it names.
func (h *handlers) writableRecord(ctx context.Context, tx pgx.Tx, p identity.Principal, entity string, id uuid.UUID) (*pipeline.Record, error) {
	if _, _, err := h.store.Current(ctx, tx, entity); err != nil {
		return nil, err
	}
	rec, err := pipeline.Get(ctx, tx, p.TenantID, id)
	if err != nil {
		return nil, err
	}
	if rec.EntityKey != entity {
		return nil, pipeline.ErrNotFound
	}
	row, err := pipeline.RowOf(ctx, tx, p, rec)
	if err != nil {
		return nil, err
	}
	if err := h.canReadRow(ctx, tx, p, rec, row); err != nil {
		return nil, err
	}
	return rec, h.acl.CanWrite(ctx, tx, p, entity, &row, &row, nil)
}

// codeAlreadyIssued writes the 409 that is stored for a replaced code.
func (h *handlers) codeAlreadyIssued(ctx context.Context) func(http.ResponseWriter) error {
	return func(w http.ResponseWriter) error {
		body, err := json.Marshal(h.reg.Body(ctx, problem.CodeAlreadyIssued))
		if err != nil {
			return fmt.Errorf("server: marshal problem: %w", err)
		}
		w.Header().Set("Content-Type", problem.ContentType)
		w.WriteHeader(http.StatusConflict)
		_, err = w.Write(body)
		return err
	}
}

// errNothingClaimed is a claim that moves nothing. Whatever the reason, the
// caller gets one 404: the difference would tell them about a code.
var errNothingClaimed = errors.New("server: the code moves no ticket")

// ClaimGuestTicket serves POST /api/v1/guest-tickets:claim.
func (h *handlers) ClaimGuestTicket(ctx context.Context, req api.ClaimGuestTicketRequestObject) (api.ClaimGuestTicketResponseObject, error) {
	p, ok := identity.FromContext(ctx)
	if !ok || p.PrincipalID == uuid.Nil {
		return nil, errNoPrincipal
	}
	g, ok := guestCodesOf(ctx)
	if !ok || h.pool == nil || h.pipe == nil {
		return nil, notImplemented()
	}
	switch {
	case p.Kind != identity.PrincipalKindExternal:
		return nil, &problemError{problem.Forbidden, nil, errors.New("staff cannot claim a guest's ticket")}
	case p.ExternalMethod != externalaccess.MethodEmail && p.ExternalMethod != externalaccess.MethodOIDC:
		return nil, &problemError{problem.ExternalNotAllowed, nil, errors.New("only a person with an account can claim a guest's ticket")}
	}
	network, ok := portalsession.Network(ctx)
	if !ok {
		return nil, errors.New("server: a claim without the caller's network")
	}
	var resp api.ClaimGuestTicket200JSONResponse
	err := tenancy.InTenantTx(ctx, h.pool, p.TenantID, func(tx pgx.Tx) error {
		b := &pgx.Batch{}
		if err := idempotency.QueueHold(ctx, tx, b); err != nil {
			return err
		}
		if err := idempotency.ResolveClaim(ctx, tx, tx.SendBatch(ctx, b).Close()); err != nil {
			return err
		}
		// After the key, so a replay is not counted; before the lookup, so a
		// wrong code is.
		if err := g.take(network, p.TenantID); err != nil {
			return err
		}
		t, err := h.claimTicket(ctx, tx, p, g.key.Subject(p.TenantID, readCode(req.Body.Code)))
		if err != nil {
			return err
		}
		resp = api.ClaimGuestTicket200JSONResponse{EntityType: t.EntityType, Id: t.ID, Number: t.Number}
		return idempotency.CompleteInTx(ctx, tx, resp.VisitClaimGuestTicketResponse)
	})
	switch {
	case errors.Is(err, idempotency.ErrSettled):
		return settledClaim{}, nil // the middleware answers from the key
	case errors.Is(err, errNothingClaimed):
		return h.notFound(ctx), nil
	case err != nil:
		return nil, err
	}
	h.log.InfoContext(ctx, "guest ticket claimed", slog.String("tenant_id", p.TenantID.String()), slog.String("record_id", resp.Id.String()))
	return resp, nil
}

// readCode is the typed code as guestcode.New spells it. Text that can't be a
// code gives "", which is nobody's and takes the same reads as a wrong code.
func readCode(typed string) string {
	code, _ := guestcode.Read(typed)
	return code
}

// claimTicket makes p the requester of the ticket the code opens, and retires
// its guest, in tx.
func (h *handlers) claimTicket(ctx context.Context, tx pgx.Tx, p identity.Principal, subject string) (guestticket.Ticket, error) {
	guest, found, err := externalaccess.LockGuest(ctx, tx, p.TenantID, subject, useGuestWait)
	if pg, ok := errors.AsType[*pgconn.PgError](err); ok && pg.Code == "55P03" { // lock_not_available
		return guestticket.Ticket{}, &problemError{problem.RetryLater, nil, err}
	}
	if err != nil {
		return guestticket.Ticket{}, err
	}
	if !found {
		return guestticket.Ticket{}, errNothingClaimed
	}
	settings, err := externalaccess.Load(ctx, tx)
	if err != nil {
		return guestticket.Ticket{}, err
	}
	if !settings.MethodOn(externalaccess.MethodGuest) {
		return guestticket.Ticket{}, errNothingClaimed
	}
	t, err := h.moveTicket(ctx, tx, p, guest, settings.ExposedTypes())
	if errors.Is(err, pipeline.ErrVersionConflict) {
		// Someone changed the ticket between the read and the write. The
		// second read sees their change.
		t, err = h.moveTicket(ctx, tx, p, guest, settings.ExposedTypes())
	}
	switch {
	case errors.Is(err, pipeline.ErrVersionConflict):
		return guestticket.Ticket{}, &problemError{problem.RetryLater, nil, err}
	case err != nil:
		return guestticket.Ticket{}, err
	}
	return t, externalaccess.RetireGuest(ctx, tx, p.TenantID, p.PrincipalID, guest)
}

// moveTicket changes the requester of the guest's live ticket to p, and
// nothing else. It runs in a savepoint, so after an error tx is as before.
func (h *handlers) moveTicket(ctx context.Context, tx pgx.Tx, p identity.Principal, guest uuid.UUID, exposed []string) (t guestticket.Ticket, err error) {
	sp, err := tx.Begin(ctx)
	if err != nil {
		return t, fmt.Errorf("server: savepoint: %w", err)
	}
	defer func() {
		if err != nil {
			if rerr := sp.Rollback(ctx); rerr != nil {
				err = fmt.Errorf("server: undo a claim: %w", errors.Join(rerr, err))
			}
			return
		}
		err = sp.Commit(ctx)
	}()
	t, live, err := guestticket.Find(ctx, sp, guest, exposed)
	if err != nil {
		return t, err
	}
	if !live {
		return t, errNothingClaimed
	}
	def, _, err := h.store.Current(ctx, sp, t.EntityType)
	if err != nil {
		return t, err
	}
	prop := ""
	for name, column := range def.FixedColumns() {
		if column == metadata.ColumnRequesterID {
			prop = name
		}
	}
	// A system write, because the access policy lets no outside user change a
	// requester; the entry still names p.
	_, err = h.pipe.Write(ctx, sp, pipeline.Command{
		Op: pipeline.OpUpdate, EntityKey: t.EntityType, RecordID: t.ID, ExpectedVersion: t.Version,
		Data: map[string]any{prop: p.PrincipalID.String()}, Actor: p, Source: pipeline.SourceSystem,
	})
	if err == nil || errors.Is(err, pipeline.ErrVersionConflict) {
		return t, err
	}
	refused, ok := errors.AsType[*problemError](h.recordError(ctx, err, nil, ""))
	if !ok || refused.code == problem.RetryLater {
		if ok {
			err = refused
		}
		return t, err
	}
	// The type's own rules refuse the change, for example an immutable
	// requester. The caller can do nothing about it; an administrator can.
	h.log.WarnContext(ctx, "guest ticket not claimed: the write was refused",
		slog.String("tenant_id", p.TenantID.String()), slog.String("record_id", t.ID.String()),
		slog.String("code", string(refused.code)), slog.Any("fields", refused.fields))
	return t, errNothingClaimed
}

// settledClaim is ClaimGuestTicket's response when the request's key was
// already taken; the idempotency middleware replaces it (see settledCreate).
type settledClaim struct{}

func (settledClaim) VisitClaimGuestTicketResponse(http.ResponseWriter) error { return nil }

func (r *notFoundResponse) VisitReissueGuestCodeResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r *notFoundResponse) VisitRevokeGuestCodeResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r *notFoundResponse) VisitClaimGuestTicketResponse(w http.ResponseWriter) error {
	return r.write(w)
}
