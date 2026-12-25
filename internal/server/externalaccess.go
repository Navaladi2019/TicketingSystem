package server

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strconv"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/api"
	"github.com/Navaladi2019/TicketingSystem/internal/audit"
	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/entitytypes"
	"github.com/Navaladi2019/TicketingSystem/internal/externalaccess"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/idempotency"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
	"github.com/Navaladi2019/TicketingSystem/internal/tenantsettings"
)

// The administrator's routes for outside access (TICK-1537; ADR-017 D13, D14):
// the settings, the customer companies, the invitations and the people. All
// are tenant admin only, checked first inside the one transaction (asAdmin).
// The tenant is the token's, so an id of another tenant's is a 404 (I2). The
// writes and their audit entries are internal/externalaccess's. No address,
// name or free text is logged.

const (
	defaultOutsideListLimit = 50
	maxOutsideListLimit     = 200
)

// WithPortalNewCodesPerDay sets the operator's limit on sign-in codes a day to
// people not seen before (NAVA_PORTAL_NEW_CODES_PER_DAY, ADR-017 D18): the
// highest new_codes_per_day a tenant may choose. Without it the limit is
// externalaccess.DefaultNewCodesPerDay.
func WithPortalNewCodesPerDay(n int) Option { return func(o *options) { o.newCodesPerDay = &n } }

// outsideResponse is a JSON answer with an optional ETag; a nil body is one
// with no content.
type outsideResponse struct {
	status int
	etag   string
	body   any
}

func (r outsideResponse) write(w http.ResponseWriter) error {
	if r.etag != "" {
		w.Header().Set("ETag", r.etag)
	}
	if r.body == nil {
		w.WriteHeader(r.status)
		return nil
	}
	return writeJSON(w, r.status, r.body)
}

func (r outsideResponse) VisitGetExternalAccessSettingsResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r outsideResponse) VisitPutExternalAccessSettingsResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r outsideResponse) VisitListExternalCustomersResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r outsideResponse) VisitCreateExternalCustomerResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r outsideResponse) VisitGetExternalCustomerResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r outsideResponse) VisitPutExternalCustomerResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r outsideResponse) VisitListExternalInvitationsResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r outsideResponse) VisitCreateExternalInvitationResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r outsideResponse) VisitWithdrawExternalInvitationResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r outsideResponse) VisitListExternalUsersResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r outsideResponse) VisitApproveExternalUserResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r outsideResponse) VisitDisableExternalUserResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r outsideResponse) VisitEnableExternalUserResponse(w http.ResponseWriter) error {
	return r.write(w)
}

func (r *notFoundResponse) VisitGetExternalCustomerResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r *notFoundResponse) VisitPutExternalCustomerResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r *notFoundResponse) VisitWithdrawExternalInvitationResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r *notFoundResponse) VisitApproveExternalUserResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r *notFoundResponse) VisitDisableExternalUserResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r *notFoundResponse) VisitEnableExternalUserResponse(w http.ResponseWriter) error {
	return r.write(w)
}

func (r *versionConflictResponse) VisitPutExternalAccessSettingsResponse(w http.ResponseWriter) error {
	return r.VisitPatchRecordResponse(w)
}
func (r *versionConflictResponse) VisitPutExternalCustomerResponse(w http.ResponseWriter) error {
	return r.VisitPatchRecordResponse(w)
}

// outsideAccessError maps an externalaccess refusal to its problem; an error
// it does not know is returned as is (500).
func outsideAccessError(err error) error {
	var (
		bad     *externalaccess.InvalidError
		refused *externalaccess.RefusedError
		secret  *audit.ErrSecretInDiff
	)
	switch {
	case errors.As(err, &bad):
		return invalidOutsideAccess(bad)
	case errors.As(err, &refused):
		return refusedOutsideAccess(refused)
	case errors.As(err, &secret):
		return &problemError{problem.ConfigSecretInContent, nil, errors.New("a value looks like a secret")}
	case errors.Is(err, externalaccess.ErrPublicDomain):
		return &problemError{problem.PublicDomain, []problem.FieldError{invalid("/domains", "public_domain")}, err}
	}
	for _, m := range []struct {
		is   error
		code problem.Code
	}{
		{authz.ErrForbidden, problem.Forbidden},
		{externalaccess.ErrIfMatchRequired, problem.IfMatchRequired},
		{externalaccess.ErrDomainTaken, problem.DomainTaken},
		{externalaccess.ErrAlreadyInvited, problem.AlreadyInvited},
		{externalaccess.ErrNotPending, problem.NotPending},
	} {
		if errors.Is(err, m.is) {
			return &problemError{m.code, nil, err}
		}
	}
	return err
}

// invalidOutsideAccess is method_not_available when that is all that is wrong,
// else invalid_external_access.
func invalidOutsideAccess(bad *externalaccess.InvalidError) *problemError {
	code := problem.MethodNotAvailable
	fields := make([]problem.FieldError, 0, len(bad.Problems))
	for _, p := range bad.Problems {
		if p.Rule != externalaccess.RuleMethodNotAvailable {
			code = problem.InvalidExternalAccess
		}
		fields = append(fields, invalid(p.Pointer, p.Rule))
	}
	return &problemError{code, fields, bad}
}

// refusedOutsideAccess is the settings part of the publish checks (CI-X13),
// with externalAccessProblem's codes and pointers into the settings document.
func refusedOutsideAccess(refused *externalaccess.RefusedError) *problemError {
	code := problem.ExternalRequesterMissing
	var fields []problem.FieldError
	for _, t := range refused.Types {
		at := "/types/" + t.Key
		for _, v := range t.Violations {
			if v.Code != externalaccess.CodeUniqueField {
				fields = append(fields, invalid(at, v.Code))
				continue
			}
			code = problem.ExternalUniqueField
			fields = append(fields, invalid(at+"/write/"+strconv.Itoa(slices.Index(t.Settings.Write, v.Field)), v.Code))
		}
	}
	return &problemError{code, fields, refused}
}

// outsideMatch reads If-Match. A value that is not a version matches none.
func outsideMatch(v *string) externalaccess.Match {
	tags, sent := tenantsettings.ParseIfMatch(v)
	return externalaccess.Match{Sent: sent, Has: func(version int64) bool {
		return slices.Contains(tags, strconv.FormatInt(version, 10))
	}}
}

func rawBody(b *json.RawMessage) json.RawMessage {
	if b == nil {
		return nil
	}
	return *b
}

// outsideWrite runs one administrator's write: fn, then the key's completion,
// in one transaction.
func (h *handlers) outsideWrite(ctx context.Context, what string, fn func(tx pgx.Tx, tenant, by uuid.UUID) (outsideResponse, error)) (outsideResponse, error) {
	p, err := h.writer(ctx)
	if err != nil {
		return outsideResponse{}, err
	}
	var resp outsideResponse
	if err := h.asAdmin(ctx, p, func(tx pgx.Tx) (err error) {
		if resp, err = fn(tx, p.TenantID, p.PrincipalID); err != nil {
			return err
		}
		return idempotency.CompleteInTx(ctx, tx, resp.write)
	}); err != nil {
		return outsideResponse{}, err
	}
	h.log.InfoContext(ctx, what, slog.String("tenant_id", p.TenantID.String()), slog.String("principal_id", p.PrincipalID.String()))
	return resp, nil
}

// outsideRead runs one administrator's read.
func (h *handlers) outsideRead(ctx context.Context, fn func(tx pgx.Tx, tenant uuid.UUID) (outsideResponse, error)) (outsideResponse, error) {
	p, err := h.writer(ctx)
	if err != nil {
		return outsideResponse{}, err
	}
	var resp outsideResponse
	err = h.asAdmin(ctx, p, func(tx pgx.Tx) (err error) {
		resp, err = fn(tx, p.TenantID)
		return err
	})
	return resp, err
}

// outsidePage is a list's answer.
type outsidePage struct {
	Items     any        `json:"items"`
	NextAfter *uuid.UUID `json:"next_after,omitempty"`
}

// listOutside answers one page of read, which takes the id to start after and
// how many rows. body shapes a row and id names it.
func listOutside[T any](ctx context.Context, h *handlers, limit *int, after *uuid.UUID,
	read func(ctx context.Context, tx pgx.Tx, tenant, after uuid.UUID, limit int) ([]T, error), id func(T) uuid.UUID, body func(T) any,
) (outsideResponse, error) {
	n, from := defaultOutsideListLimit, uuid.Nil
	if limit != nil {
		if n = *limit; n < 1 || n > maxOutsideListLimit {
			return outsideResponse{}, listInvalid("/query/limit", "range")
		}
	}
	if after != nil {
		from = *after
	}
	return h.outsideRead(ctx, func(tx pgx.Tx, tenant uuid.UUID) (outsideResponse, error) {
		rows, err := read(ctx, tx, tenant, from, n+1)
		if err != nil {
			return outsideResponse{}, err
		}
		page := outsidePage{}
		if len(rows) > n {
			rows = rows[:n]
			next := id(rows[n-1])
			page.NextAfter = &next
		}
		items := make([]any, 0, len(rows))
		for _, r := range rows {
			items = append(items, body(r))
		}
		page.Items = items
		return outsideResponse{status: http.StatusOK, body: page}, nil
	})
}

// outsideWarning is the JSON of an ExternalAccessWarning.
type outsideWarning struct {
	Code   string   `json:"code"`
	Type   string   `json:"type,omitempty"`
	Fields []string `json:"fields,omitempty"`
}

func (h *handlers) outsideSettings(ctx context.Context, tx pgx.Tx, s externalaccess.Stored) (outsideResponse, error) {
	found, err := externalaccess.Warnings(ctx, tx, s.Settings, h.store, entitytypes.ErrNotFound)
	if err != nil {
		return outsideResponse{}, err
	}
	warnings := make([]outsideWarning, 0, len(found))
	for _, w := range found {
		warnings = append(warnings, outsideWarning(w))
	}
	return outsideResponse{status: http.StatusOK, etag: etag(s.Version), body: struct {
		Settings externalaccess.Settings `json:"settings"`
		Warnings []outsideWarning        `json:"warnings"`
	}{s.Settings, warnings}}, nil
}

// GetExternalAccessSettings serves GET /api/v1/tenant/settings/external-access.
func (h *handlers) GetExternalAccessSettings(ctx context.Context, _ api.GetExternalAccessSettingsRequestObject) (api.GetExternalAccessSettingsResponseObject, error) {
	resp, err := h.outsideRead(ctx, func(tx pgx.Tx, tenant uuid.UUID) (outsideResponse, error) {
		s, err := externalaccess.LoadStored(ctx, tx, tenant)
		if err != nil {
			return outsideResponse{}, err
		}
		return h.outsideSettings(ctx, tx, s)
	})
	if err != nil {
		return nil, outsideAccessError(err)
	}
	return resp, nil
}

// PutExternalAccessSettings serves PUT /api/v1/tenant/settings/external-access.
// Check order: admin (403), If-Match (428), the document (422), then under the
// tenant's outside-access lock the version (412) and what the document names
// (422).
func (h *handlers) PutExternalAccessSettings(ctx context.Context, req api.PutExternalAccessSettingsRequestObject) (api.PutExternalAccessSettingsResponseObject, error) {
	maxCodes := externalaccess.DefaultNewCodesPerDay
	if h.newCodesPerDay != nil {
		maxCodes = *h.newCodesPerDay
	}
	match := outsideMatch(req.Params.IfMatch)
	resp, err := h.outsideWrite(ctx, "outside access settings set", func(tx pgx.Tx, tenant, by uuid.UUID) (outsideResponse, error) {
		if !match.Sent {
			return outsideResponse{}, externalaccess.ErrIfMatchRequired
		}
		next, err := externalaccess.DecodeSettings(rawBody(req.Body), maxCodes)
		if err != nil {
			return outsideResponse{}, err
		}
		s, err := externalaccess.PutSettings(ctx, tx, tenant, by, next, match, h.store, entitytypes.ErrNotFound)
		if err != nil {
			return outsideResponse{}, err
		}
		return h.outsideSettings(ctx, tx, s)
	})
	if c, ok := errors.AsType[*externalaccess.ConflictError](err); ok {
		return h.versionConflict(ctx, c.Current), nil
	}
	if err != nil {
		return nil, outsideAccessError(err)
	}
	return resp, nil
}

// outsideCustomer is the JSON of an ExternalCustomer.
type outsideCustomer struct {
	ID      uuid.UUID `json:"id"`
	Name    string    `json:"name"`
	Enabled bool      `json:"enabled"`
	Domains []string  `json:"domains"`
	Version int64     `json:"version"`
}

func customerBody(c externalaccess.Customer) any { return outsideCustomer(c) }

func customerResponse(status int, c externalaccess.Customer) outsideResponse {
	return outsideResponse{status: status, etag: etag(c.Version), body: customerBody(c)}
}

// ListExternalCustomers serves GET /api/v1/external-customers.
func (h *handlers) ListExternalCustomers(ctx context.Context, req api.ListExternalCustomersRequestObject) (api.ListExternalCustomersResponseObject, error) {
	resp, err := listOutside(ctx, h, req.Params.Limit, req.Params.After, externalaccess.ListCustomers,
		func(c externalaccess.Customer) uuid.UUID { return c.ID }, customerBody)
	if err != nil {
		return nil, outsideAccessError(err)
	}
	return resp, nil
}

// CreateExternalCustomer serves POST /api/v1/external-customers.
func (h *handlers) CreateExternalCustomer(ctx context.Context, req api.CreateExternalCustomerRequestObject) (api.CreateExternalCustomerResponseObject, error) {
	resp, err := h.outsideWrite(ctx, "customer company added", func(tx pgx.Tx, tenant, by uuid.UUID) (outsideResponse, error) {
		in, err := externalaccess.DecodeCustomer(rawBody(req.Body))
		if err != nil {
			return outsideResponse{}, err
		}
		c, err := externalaccess.CreateCustomer(ctx, tx, tenant, by, in)
		return customerResponse(http.StatusCreated, c), err
	})
	if err != nil {
		return nil, outsideAccessError(err)
	}
	return resp, nil
}

// GetExternalCustomer serves GET /api/v1/external-customers/{id}.
func (h *handlers) GetExternalCustomer(ctx context.Context, req api.GetExternalCustomerRequestObject) (api.GetExternalCustomerResponseObject, error) {
	resp, err := h.outsideRead(ctx, func(tx pgx.Tx, tenant uuid.UUID) (outsideResponse, error) {
		c, err := externalaccess.GetCustomer(ctx, tx, tenant, req.Id)
		return customerResponse(http.StatusOK, c), err
	})
	switch {
	case errors.Is(err, externalaccess.ErrNotFound):
		return h.notFound(ctx), nil
	case err != nil:
		return nil, outsideAccessError(err)
	}
	return resp, nil
}

// PutExternalCustomer serves PUT /api/v1/external-customers/{id}.
func (h *handlers) PutExternalCustomer(ctx context.Context, req api.PutExternalCustomerRequestObject) (api.PutExternalCustomerResponseObject, error) {
	match := outsideMatch(req.Params.IfMatch)
	resp, err := h.outsideWrite(ctx, "customer company set", func(tx pgx.Tx, tenant, by uuid.UUID) (outsideResponse, error) {
		if !match.Sent {
			return outsideResponse{}, externalaccess.ErrIfMatchRequired
		}
		in, err := externalaccess.DecodeCustomer(rawBody(req.Body))
		if err != nil {
			return outsideResponse{}, err
		}
		c, err := externalaccess.UpdateCustomer(ctx, tx, tenant, by, req.Id, in, match)
		return customerResponse(http.StatusOK, c), err
	})
	if c, ok := errors.AsType[*externalaccess.ConflictError](err); ok {
		return h.versionConflict(ctx, c.Current), nil
	}
	switch {
	case errors.Is(err, externalaccess.ErrNotFound):
		return h.notFound(ctx), nil
	case err != nil:
		return nil, outsideAccessError(err)
	}
	return resp, nil
}

// ListExternalInvitations serves GET /api/v1/external-invitations.
func (h *handlers) ListExternalInvitations(ctx context.Context, req api.ListExternalInvitationsRequestObject) (api.ListExternalInvitationsResponseObject, error) {
	resp, err := listOutside(ctx, h, req.Params.Limit, req.Params.After, externalaccess.ListInvitations,
		func(v externalaccess.Invitation) uuid.UUID { return v.ID }, func(v externalaccess.Invitation) any { return v })
	if err != nil {
		return nil, outsideAccessError(err)
	}
	return resp, nil
}

// CreateExternalInvitation serves POST /api/v1/external-invitations. It sends
// no mail (S73).
func (h *handlers) CreateExternalInvitation(ctx context.Context, req api.CreateExternalInvitationRequestObject) (api.CreateExternalInvitationResponseObject, error) {
	resp, err := h.outsideWrite(ctx, "outside user invited", func(tx pgx.Tx, tenant, by uuid.UUID) (outsideResponse, error) {
		in, err := externalaccess.DecodeInvitation(rawBody(req.Body))
		if err != nil {
			return outsideResponse{}, err
		}
		v, err := externalaccess.Invite(ctx, tx, tenant, by, in)
		return outsideResponse{status: http.StatusCreated, body: v}, err
	})
	if err != nil {
		return nil, outsideAccessError(err)
	}
	return resp, nil
}

// WithdrawExternalInvitation serves DELETE /api/v1/external-invitations/{id}.
func (h *handlers) WithdrawExternalInvitation(ctx context.Context, req api.WithdrawExternalInvitationRequestObject) (api.WithdrawExternalInvitationResponseObject, error) {
	resp, err := h.outsideWrite(ctx, "invitation withdrawn", func(tx pgx.Tx, tenant, by uuid.UUID) (outsideResponse, error) {
		return outsideResponse{status: http.StatusNoContent}, externalaccess.Withdraw(ctx, tx, tenant, by, req.Id)
	})
	switch {
	case errors.Is(err, externalaccess.ErrNotFound):
		return h.notFound(ctx), nil
	case err != nil:
		return nil, outsideAccessError(err)
	}
	return resp, nil
}

// ListExternalUsers serves GET /api/v1/external-users.
func (h *handlers) ListExternalUsers(ctx context.Context, req api.ListExternalUsersRequestObject) (api.ListExternalUsersResponseObject, error) {
	resp, err := listOutside(ctx, h, req.Params.Limit, req.Params.After, externalaccess.ListPeople,
		func(p externalaccess.Person) uuid.UUID { return p.ID }, func(p externalaccess.Person) any { return p })
	if err != nil {
		return nil, outsideAccessError(err)
	}
	return resp, nil
}

// personAction runs one action on a person. A staff id is ErrNotFound.
func (h *handlers) personAction(ctx context.Context, what string, act func(tx pgx.Tx, tenant, by uuid.UUID) (externalaccess.Person, error)) (outsideResponse, error) {
	return h.outsideWrite(ctx, what, func(tx pgx.Tx, tenant, by uuid.UUID) (outsideResponse, error) {
		p, err := act(tx, tenant, by)
		return outsideResponse{status: http.StatusOK, body: p}, err
	})
}

// ApproveExternalUser serves POST /api/v1/external-users/{id}:approve.
func (h *handlers) ApproveExternalUser(ctx context.Context, req api.ApproveExternalUserRequestObject) (api.ApproveExternalUserResponseObject, error) {
	resp, err := h.personAction(ctx, "outside user approved", func(tx pgx.Tx, tenant, by uuid.UUID) (externalaccess.Person, error) {
		return externalaccess.ApprovePerson(ctx, tx, tenant, by, req.Id)
	})
	switch {
	case errors.Is(err, externalaccess.ErrNotFound):
		return h.notFound(ctx), nil
	case err != nil:
		return nil, outsideAccessError(err)
	}
	return resp, nil
}

// DisableExternalUser serves POST /api/v1/external-users/{id}:disable.
func (h *handlers) DisableExternalUser(ctx context.Context, req api.DisableExternalUserRequestObject) (api.DisableExternalUserResponseObject, error) {
	resp, err := h.personAction(ctx, "outside user disabled", func(tx pgx.Tx, tenant, by uuid.UUID) (externalaccess.Person, error) {
		return externalaccess.SetPersonEnabled(ctx, tx, tenant, by, req.Id, false)
	})
	switch {
	case errors.Is(err, externalaccess.ErrNotFound):
		return h.notFound(ctx), nil
	case err != nil:
		return nil, outsideAccessError(err)
	}
	return resp, nil
}

// EnableExternalUser serves POST /api/v1/external-users/{id}:enable.
func (h *handlers) EnableExternalUser(ctx context.Context, req api.EnableExternalUserRequestObject) (api.EnableExternalUserResponseObject, error) {
	resp, err := h.personAction(ctx, "outside user enabled", func(tx pgx.Tx, tenant, by uuid.UUID) (externalaccess.Person, error) {
		return externalaccess.SetPersonEnabled(ctx, tx, tenant, by, req.Id, true)
	})
	switch {
	case errors.Is(err, externalaccess.ErrNotFound):
		return h.notFound(ctx), nil
	case err != nil:
		return nil, outsideAccessError(err)
	}
	return resp, nil
}
