package server

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/api"
	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/entitytypes"
	"github.com/Navaladi2019/TicketingSystem/internal/externalaccess"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/cursor"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/idempotency"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// Entity-type endpoints (TICK-343, P3-05a; publish is TICK-365, P3-05b).

const (
	listEntityTypesRoute = "listEntityTypes"
	defaultListLimit     = 50
	maxNameRunes         = 120
	// maxKeyBytes bounds a looked-up key: it cannot exist beyond it.
	maxKeyBytes = 64
)

var (
	keyPattern    = regexp.MustCompile(`^[a-z][a-z0-9_]{1,40}$`)
	prefixPattern = regexp.MustCompile(`^[A-Z]{2,6}$`)
)

var errNotConfigured = errors.New("entity types: database not configured")

func notImplemented() error {
	return &problemError{problem.NotImplemented, nil, errNotConfigured}
}

// ListEntityTypes serves GET /api/v1/entity-types.
func (h *handlers) ListEntityTypes(ctx context.Context, req api.ListEntityTypesRequestObject) (api.ListEntityTypesResponseObject, error) {
	p, ok := identity.FromContext(ctx)
	if !ok {
		return nil, errNoPrincipal
	}
	if h.pool == nil || h.cursors == nil {
		return nil, notImplemented()
	}
	limit := defaultListLimit
	if req.Params.Limit != nil {
		limit = *req.Params.Limit
	}
	// The listing has no filter, so the claims' query hash is that of no query.
	claims, err := cursor.ClaimsFor(ctx, listEntityTypesRoute, url.Values{})
	if err != nil {
		return nil, err
	}
	after := ""
	if req.Params.Cursor != nil {
		pos, err := h.cursors.Decode(claims, *req.Params.Cursor)
		if err != nil {
			return nil, &problemError{problem.InvalidCursor, nil, err}
		}
		after = string(pos)
	}
	var rows []entitytypes.Summary
	if err := tenancy.InTenantTx(ctx, h.pool, p.TenantID, func(tx pgx.Tx) (err error) {
		if p.Kind == identity.PrincipalKindExternal {
			// ADR-017 D9: an outside user lists only the exposed types, none
			// while access is off; pages stay full (the filter is in the query).
			s, err := externalaccess.Load(ctx, tx)
			if err != nil {
				return err
			}
			rows, err = h.store.ListOnly(ctx, tx, s.ExposedTypes(), after, limit+1)
			return err
		}
		rows, err = h.store.List(ctx, tx, after, limit+1)
		return err
	}); err != nil {
		return nil, err
	}
	out := api.EntityTypeList{Items: make([]api.EntityTypeSummary, 0, min(len(rows), limit))}
	for _, r := range rows[:min(len(rows), limit)] {
		out.Items = append(out.Items, api.EntityTypeSummary{
			Key: r.Key, Name: r.Name, NumberPrefix: r.NumberPrefix, NumberingMode: api.EntityTypeSummaryNumberingMode(r.NumberingMode), CurrentVersion: r.CurrentVersion, UpdatedAt: r.UpdatedAt,
		})
	}
	if len(rows) > limit {
		next, err := h.cursors.Encode(claims, []byte(rows[limit-1].Key))
		if err != nil {
			return nil, err
		}
		out.NextCursor = &next
	}
	return api.ListEntityTypes200JSONResponse(out), nil
}

// GetEntityType serves GET /api/v1/entity-types/{key}.
func (h *handlers) GetEntityType(ctx context.Context, req api.GetEntityTypeRequestObject) (api.GetEntityTypeResponseObject, error) {
	r, err := h.readVersion(ctx, req.Key, 0)
	if err != nil {
		return nil, err
	}
	return r, nil
}

const (
	listBackfillFailuresRoute = "listEntityTypeBackfillFailures"
	maxBackfillFailuresLimit  = 100
)

// ListEntityTypeBackfillFailures serves
// GET /api/v1/entity-types/{key}/backfill/failures (ADR-009 D10): the newest
// job's failure rows, keyset by record_id. It needs the permission publishing
// a version needs; a caller without it, an unknown key and another tenant's
// key all get the one 404, so the route does not say whether a type exists.
// It reads only, as nava_app, with SELECT.
func (h *handlers) ListEntityTypeBackfillFailures(ctx context.Context, req api.ListEntityTypeBackfillFailuresRequestObject) (api.ListEntityTypeBackfillFailuresResponseObject, error) {
	p, ok := identity.FromContext(ctx)
	if !ok || p.PrincipalID == uuid.Nil {
		return nil, errNoPrincipal
	}
	if h.pool == nil || h.cursors == nil {
		return nil, notImplemented()
	}
	limit := defaultListLimit
	if req.Params.Limit != nil {
		limit = *req.Params.Limit
	}
	if limit < 1 || limit > maxBackfillFailuresLimit {
		return nil, listInvalid("/limit", "range")
	}
	claims, err := cursor.ClaimsFor(ctx, listBackfillFailuresRoute, url.Values{"_key": {req.Key}})
	if err != nil {
		return nil, err
	}
	after := uuid.Nil
	if req.Params.Cursor != nil {
		pos, err := h.cursors.Decode(claims, *req.Params.Cursor)
		if err != nil {
			return nil, &problemError{problem.InvalidCursor, nil, err}
		}
		if after, err = uuid.ParseBytes(pos); err != nil {
			return nil, &problemError{problem.InvalidCursor, nil, err}
		}
	}
	var rows []entitytypes.BackfillFailure
	err = tenancy.InTenantTx(ctx, h.pool, p.TenantID, func(tx pgx.Tx) (err error) {
		if err := authz.RequireTenantAdminTx(ctx, tx, p); err != nil {
			return err
		}
		if impossibleKey(req.Key) {
			return entitytypes.ErrNotFound // cannot exist, and must not reach the database
		}
		rows, err = h.store.BackfillFailures(ctx, tx, p.TenantID, req.Key, after, limit+1)
		return err
	})
	switch {
	case errors.Is(err, authz.ErrForbidden), errors.Is(err, entitytypes.ErrNotFound):
		return h.notFound(ctx), nil
	case err != nil:
		return nil, err
	}
	out := api.BackfillFailureList{Items: make([]api.BackfillFailure, 0, min(len(rows), limit))}
	for _, r := range rows[:min(len(rows), limit)] {
		out.Items = append(out.Items, api.BackfillFailure{RecordId: r.RecordID, Code: r.Code})
	}
	if len(rows) > limit {
		next, err := h.cursors.Encode(claims, []byte(rows[limit-1].RecordID.String()))
		if err != nil {
			return nil, err
		}
		out.NextCursor = &next
	}
	return api.ListEntityTypeBackfillFailures200JSONResponse(out), nil
}

// GetEntityTypeVersion serves GET /api/v1/entity-types/{key}/versions/{n}.
func (h *handlers) GetEntityTypeVersion(ctx context.Context, req api.GetEntityTypeVersionRequestObject) (api.GetEntityTypeVersionResponseObject, error) {
	if req.N < 1 {
		return h.notFound(ctx), nil
	}
	r, err := h.readVersion(ctx, req.Key, int(req.N))
	if err != nil {
		return nil, err
	}
	return r, nil
}

// versionReply is either the version or the 404.
type versionReply interface {
	api.GetEntityTypeResponseObject
	api.GetEntityTypeVersionResponseObject
}

// readVersion reads the current version (version 0) or the given one. An
// unknown key, another tenant's key and a missing version give the one 404.
func (h *handlers) readVersion(ctx context.Context, key string, version int) (versionReply, error) {
	p, ok := identity.FromContext(ctx)
	if !ok {
		return nil, errNoPrincipal
	}
	if h.pool == nil {
		return nil, notImplemented()
	}
	if len(key) > maxKeyBytes || !utf8.ValidString(key) || strings.IndexByte(key, 0) >= 0 {
		return h.notFound(ctx), nil // cannot exist, and must not reach the database
	}
	var (
		v  *entitytypes.Version
		bf *entitytypes.BackfillStatus
		fs json.RawMessage
	)
	err := tenancy.InTenantTx(ctx, h.pool, p.TenantID, func(tx pgx.Tx) (err error) {
		if version == 0 {
			if v, err = h.store.GetCurrent(ctx, tx, key); err != nil {
				return err
			}
			// ADR-017 D9: an outside user asking for a type the tenant does
			// not expose gets the unknown type's 404.
			if err = exposedType(ctx, tx, p, key); err != nil {
				return err
			}
			// ADR-009 D10: the current version's read carries the newest job.
			if bf, err = h.store.NewestBackfill(ctx, tx, p.TenantID, key); err != nil {
				return err
			}
			// ADR-015 D11: the schema a form renders, only for a type with categories.
			if v.Categories != nil {
				var c *metadata.Compiled
				if c, err = h.store.Version(ctx, tx, key, v.Version); err == nil {
					fs, err = c.FormSchema()
				}
				if err != nil {
					return err
				}
			}
		} else {
			if v, err = h.store.GetVersion(ctx, tx, key, version); err != nil {
				return err
			}
			if err = exposedType(ctx, tx, p, key); err != nil {
				return err
			}
		}
		if p.Kind == identity.PrincipalKindExternal {
			// ADR-017-E1 E1-6: only the fields the caller may read or write,
			// in any version, and no backfill job (staff work).
			v, fs, err = h.outsideType(ctx, tx, p, key, v, fs)
			bf = nil
		}
		return err
	})
	switch {
	case errors.Is(err, entitytypes.ErrNotFound):
		return h.notFound(ctx), nil
	case err != nil:
		return nil, err
	}
	return &entityTypeResponse{status: http.StatusOK, v: v, backfill: bf, formSchema: fs}, nil
}

// outsideType is v and its form schema fs as an outside user sees them: only
// the properties its bound policy lets it read or write (outsideVersion).
func (h *handlers) outsideType(ctx context.Context, tx pgx.Tx, p identity.Principal, key string, v *entitytypes.Version, fs json.RawMessage) (*entitytypes.Version, json.RawMessage, error) {
	pol, err := h.policy(ctx, tx, p, key)
	if err != nil {
		return nil, nil, err
	}
	c, err := h.store.Version(ctx, tx, key, v.Version)
	if err != nil {
		return nil, nil, err
	}
	visible := func(f string) bool { return authz.Readable(pol, p, f) || authz.Writable(pol, p, f) }
	return outsideVersion(v, fs, c.Selector(), visible)
}

// createRequest is the body of POST /api/v1/entity-types, field by field.
type createRequest struct {
	key, name, prefix string
	def               metadata.Definition
}

// CreateEntityType serves POST /api/v1/entity-types. The admin check comes
// first, inside the create transaction; the body is read no further than as
// well-formed JSON before it.
func (h *handlers) CreateEntityType(ctx context.Context, req api.CreateEntityTypeRequestObject) (api.CreateEntityTypeResponseObject, error) {
	p, ok := identity.FromContext(ctx)
	if !ok {
		return nil, errNoPrincipal
	}
	if h.pool == nil {
		return nil, notImplemented()
	}
	var raw json.RawMessage
	if req.Body != nil {
		raw = *req.Body
	}
	var v *entitytypes.Version
	err := tenancy.InTenantTx(ctx, h.pool, p.TenantID, func(tx pgx.Tx) error {
		if err := authz.RequireTenantAdminTx(ctx, tx, p); err != nil {
			return err
		}
		cr, perr := parseCreate(raw, h.categoriesEnabled)
		if perr != nil { // a secret reaches secretProblem below through problemError.Unwrap
			return perr
		}
		var err error
		if v, err = h.store.Create(ctx, tx, p.TenantID, entitytypes.NewInput{Name: cr.name, PublishedBy: p.PrincipalID, Definition: cr.def}); err != nil {
			return err
		}
		// The key completes in this transaction, with the write (TICK-482).
		return idempotency.CompleteInTx(ctx, tx, (&entityTypeResponse{status: http.StatusCreated, v: v}).VisitCreateEntityTypeResponse)
	})
	var (
		secret   *entitytypes.SecretInContentError
		required *entitytypes.SecretRequiredError
		external *entitytypes.ExternalAccessError
		quota    *entitytypes.IndexQuotaError
		invalidD *metadata.ErrInvalidDefinition
		conflict *metadata.CategoryFieldConflictError
	)
	switch {
	case errors.Is(err, authz.ErrForbidden):
		return nil, &problemError{problem.Forbidden, nil, err}
	case errors.As(err, &conflict):
		return nil, categoryConflictProblem(conflict, err)
	case errors.As(err, &invalidD): // the store's own CheckStorable; parseCreate ran it first
		fields := make([]problem.FieldError, len(invalidD.Paths))
		for i, path := range invalidD.Paths {
			fields[i] = invalid("/definition"+path, "invalid")
		}
		return nil, unprocessable(fields...)
	case errors.As(err, &external):
		return nil, externalAccessProblem(external, err)
	case errors.Is(err, entitytypes.ErrKeyExists):
		return nil, &problemError{problem.EntityTypeExists, nil, err}
	case errors.Is(err, entitytypes.ErrPrefixTaken):
		return nil, &problemError{problem.NumberPrefixTaken, nil, err}
	case errors.As(err, &quota):
		return nil, &problemError{problem.IndexQuotaExceeded, pointerErrors(quota.Paths, "index_quota_exceeded"), err}
	case errors.As(err, &secret):
		return nil, h.secretProblem(ctx, secret, err)
	case errors.As(err, &required):
		return nil, h.secretRequiredProblem(ctx, required, err)
	case err != nil:
		return nil, err
	}
	h.log.InfoContext(ctx, "entity type created",
		slog.String("tenant_id", p.TenantID.String()), slog.String("entity_key", v.Key), slog.Int("version", v.Version))
	return &entityTypeResponse{status: http.StatusCreated, v: v}, nil
}

// PublishEntityTypeVersion serves POST /api/v1/entity-types/{key}/versions.
// Like create, the admin check is first and inside the one transaction that
// locks, classifies and writes. published_by is always the principal; a
// request with none is refused before any row is touched.
func (h *handlers) PublishEntityTypeVersion(ctx context.Context, req api.PublishEntityTypeVersionRequestObject) (api.PublishEntityTypeVersionResponseObject, error) {
	p, ok := identity.FromContext(ctx)
	if !ok || p.PrincipalID == uuid.Nil {
		return nil, errNoPrincipal
	}
	if h.pool == nil {
		return nil, notImplemented()
	}
	var raw json.RawMessage
	if req.Body != nil {
		raw = *req.Body
	}
	var v *entitytypes.Version
	var modeOnly bool
	err := tenancy.InTenantTx(ctx, h.pool, p.TenantID, func(tx pgx.Tx) error {
		// TODO(TODO-S18-01): a definition publish of req.Key (a link, a bump
		// of the pinned format version, an unpin, a mode change) must pass the
		// same per-type right as "re-publish linked types" (canPublishType,
		// ADR-005 §3.7 C11 (5)); today it checks the tenant-admin right only.
		if err := authz.RequireTenantAdminTx(ctx, tx, p); err != nil {
			return err
		}
		// The key shape is checked before the body, so an impossible key gets
		// the same 404 whatever the body is.
		if len(req.Key) > maxKeyBytes || !utf8.ValidString(req.Key) || strings.IndexByte(req.Key, 0) >= 0 {
			return entitytypes.ErrNotFound // cannot exist, and must not reach the database
		}
		pr, perr := parsePublish(raw)
		if perr != nil {
			return perr
		}
		modeOnly = pr.def == nil
		if pr.def != nil && hasCategories(pr.def.Categories) && !h.categoriesEnabled {
			return categoriesOff()
		}
		// If-Match is optional here (the contract only adds to /api/v1): sent,
		// it must name the current version, checked under the row lock.
		var expected []int
		if versions, ok := ifMatchVersions(req.Params.IfMatch); ok {
			for _, n := range versions {
				expected = append(expected, int(n))
			}
		}
		var err error
		// The mode is set first, so a publish in the same request reads it.
		if pr.hasMode {
			if _, err = h.store.SetNumberingMode(ctx, tx, entitytypes.SetNumberingModeInput{Key: req.Key, Mode: pr.mode, By: p.PrincipalID, ExpectedVersion: expected}); err != nil {
				return err
			}
		}
		if pr.def != nil {
			v, err = h.store.Publish(ctx, tx, p.TenantID, entitytypes.PublishInput{
				Key: req.Key, PublishedBy: p.PrincipalID, Definition: *pr.def, ClearLayout: pr.clearLayout, ClearCategories: pr.clearCategories,
				NumberFormat: pr.format, ExpectedVersion: expected,
			})
		} else { // a mode-only change publishes no version: the reply is the current one
			v, err = h.store.GetCurrent(ctx, tx, req.Key)
		}
		if err != nil {
			return err
		}
		// The key completes in this transaction, with the write (TICK-482).
		return idempotency.CompleteInTx(ctx, tx, (&entityTypeResponse{status: http.StatusCreated, v: v}).VisitPublishEntityTypeVersionResponse)
	})
	switch {
	case errors.Is(err, authz.ErrForbidden):
		return nil, &problemError{problem.Forbidden, nil, err}
	case errors.Is(err, entitytypes.ErrNotFound):
		return h.notFound(ctx), nil
	}
	var conflict *entitytypes.ConflictError
	if errors.As(err, &conflict) {
		return h.versionConflict(ctx, int64(conflict.Current)), nil
	}
	if pe := h.definitionProblem(ctx, err); pe != nil {
		return nil, pe
	}
	if err != nil {
		return nil, err
	}
	if modeOnly {
		h.log.InfoContext(ctx, "entity type numbering mode changed",
			slog.String("tenant_id", p.TenantID.String()), slog.String("entity_key", v.Key),
			slog.String("numbering_mode", string(v.NumberingMode)))
	} else {
		h.log.InfoContext(ctx, "entity type version published",
			slog.String("tenant_id", p.TenantID.String()), slog.String("entity_key", v.Key),
			slog.Int("version", v.Version), slog.String("compat", v.Compat))
	}
	return &entityTypeResponse{status: http.StatusCreated, v: v}, nil
}

// definitionProblem maps the refusals of a definition publish (Store.Publish)
// to their 422, 409 or 400 problem; nil when err is none of them. The
// publish route and the coupled publish of PUT access share it.
func (h *handlers) definitionProblem(ctx context.Context, err error) *problemError {
	var (
		breaking *entitytypes.BreakingError
		overlap  *entitytypes.OverlapError
		token    *entitytypes.FieldTokenError
		invalidD *metadata.ErrInvalidDefinition
		layout   *metadata.ErrInvalidLayout
		refused  *metadata.RefusalError
		secret   *entitytypes.SecretInContentError
		required *entitytypes.SecretRequiredError
		quota    *entitytypes.IndexQuotaError
		busy     *entitytypes.FieldIndexBusyError
		trigger  *entitytypes.TriggerReferenceError
		external *entitytypes.ExternalAccessError
	)
	var conflict *metadata.CategoryFieldConflictError
	switch {
	case errors.As(err, &conflict):
		return categoryConflictProblem(conflict, err)
	case errors.As(err, &refused):
		return refusalProblem(refused, "/definition", err)
	case errors.As(err, &quota):
		return &problemError{problem.IndexQuotaExceeded, pointerErrors(quota.Paths, "index_quota_exceeded"), err}
	case errors.As(err, &busy):
		return &problemError{problem.FieldIndexBusy, pointerErrors(busy.Paths, "field_index_busy"), err}
	case errors.As(err, &secret):
		return h.secretProblem(ctx, secret, err)
	case errors.As(err, &required):
		return h.secretRequiredProblem(ctx, required, err)
	case errors.Is(err, entitytypes.ErrFormatNotFound), errors.As(err, &overlap):
		return formatLinkProblem(err)
	case errors.As(err, &token):
		return fieldTokenProblem(token, err)
	case errors.As(err, &trigger):
		fields := make([]problem.FieldError, len(trigger.Refs))
		for i, ref := range trigger.Refs {
			fields[i] = problem.FieldError{
				Pointer: "/definition/schema/properties/" + strings.NewReplacer("~", "~0", "/", "~1").Replace(ref.Field),
				Rule:    "trigger_reference",
				Detail:  "used by the date trigger of workflow " + ref.Workflow,
			}
		}
		return &problemError{problem.TriggerReference, fields, err}
	case errors.As(err, &external):
		return externalAccessProblem(external, err)
	case errors.As(err, &breaking):
		fields := make([]problem.FieldError, len(breaking.Paths))
		for i, path := range breaking.Paths {
			fields[i] = invalid("/definition"+path, "breaking")
		}
		return &problemError{problem.SchemaBreakingChange, fields, err}
	case errors.As(err, &layout):
		return layoutProblem(layout, err)
	case errors.As(err, &invalidD):
		fields := make([]problem.FieldError, len(invalidD.Paths))
		for i, path := range invalidD.Paths {
			fields[i] = invalid("/definition"+path, "invalid")
		}
		return unprocessable(fields...)
	}
	return nil
}

// parsePublish validates the publish body: a `definition`, a `numbering_mode`
// or both, and never a number_prefix, which does not change after create. The
// definition itself is compiled by the store against the stored key and prefix.
func parsePublish(raw json.RawMessage) (publishRequest, *problemError) {
	fields, fe := decodeBody(raw)
	if fe != nil {
		return publishRequest{}, unprocessable(*fe)
	}
	var bad []problem.FieldError
	if _, present := fields["number_prefix"]; present {
		bad = append(bad, invalid("/number_prefix", "immutable"))
	}
	var out publishRequest
	_, out.hasMode = fields["numbering_mode"]
	if rawFmt, present := fields["number_format"]; present {
		var ok bool
		if out.format, ok = parseFormatLink(rawFmt); !ok {
			bad = append(bad, invalid("/number_format", "invalid"))
		}
	}
	var modeBad bool
	if out.mode, modeBad = parseNumberingMode(fields); modeBad {
		bad = append(bad, invalid("/numbering_mode", "invalid"))
	}
	var def struct {
		Schema       json.RawMessage     `json:"schema"`
		FixedColumns map[string]string   `json:"fixed_columns"`
		States       metadata.StateModel `json:"states"`
		Layout       json.RawMessage     `json:"layout"`
		Categories   json.RawMessage     `json:"categories"`
	}
	defRaw, present := fields["definition"]
	switch {
	case !present && !out.hasMode:
		bad = append(bad, invalid("/definition", "required"))
	case !present: // a mode-only change; a number_format needs a definition to publish
		if out.format.Set {
			bad = append(bad, invalid("/definition", "required"))
		}
	case json.Unmarshal(defRaw, &def) != nil:
		bad = append(bad, invalid("/definition", "type"))
	default:
		out.def = &metadata.Definition{Schema: def.Schema, FixedColumns: def.FixedColumns, States: def.States}
		switch {
		case def.Categories == nil: // absent: the publish keeps the stored categories
		case string(def.Categories) == "null":
			out.clearCategories = true
		default:
			out.def.Categories = def.Categories
		}
	}
	if len(bad) > 0 {
		return publishRequest{}, unprocessable(bad...)
	}
	switch {
	case def.Layout == nil: // absent: the publish keeps the stored layout
	case string(def.Layout) == "null":
		out.clearLayout = true
	default:
		var err error
		if out.def.Layout, err = metadata.ParseLayout(def.Layout); err != nil {
			if inv, ok := errors.AsType[*metadata.ErrInvalidLayout](err); ok {
				return publishRequest{}, layoutProblem(inv, err)
			}
			return publishRequest{}, &problemError{problem.InternalError, nil, err}
		}
	}
	return out, nil
}

// publishRequest is the body of POST /api/v1/entity-types/{key}/versions: a
// definition to publish, a numbering mode to set, or both.
type publishRequest struct {
	def     *metadata.Definition // nil: a mode-only change
	mode    metadata.NumberingMode
	hasMode bool
	// format is the number-format change; its zero value keeps the pinned one.
	format entitytypes.NumberFormatChange
	// clearLayout: the definition's layout is null. An absent one keeps the
	// stored layout.
	clearLayout bool
	// clearCategories: the definition's categories are null (ADR-015 D6). An
	// absent member keeps the stored ones.
	clearCategories bool
}

// categoriesOff is the 422 of ADR-015 D12 for a request that sets categories
// while the switch is off.
func categoriesOff() *problemError {
	return &problemError{problem.CategoriesNotEnabled, []problem.FieldError{invalid("/definition/categories", "not_enabled")}, errors.New("server: categories are not enabled")}
}

// hasCategories reports whether a definition's categories member is present
// and not null.
func hasCategories(raw json.RawMessage) bool { return raw != nil && string(raw) != "null" }

// categoryConflictProblem is the 422 category_field_conflict of ADR-015 D2:
// one error per clash, the store's pointers under /definition.
func categoryConflictProblem(e *metadata.CategoryFieldConflictError, err error) *problemError {
	fields := make([]problem.FieldError, len(e.Paths))
	for i, path := range e.Paths {
		fields[i] = invalid("/definition"+path, "category_field_conflict")
	}
	return &problemError{problem.InvalidDefinition, fields, err}
}

// layoutProblem is the 422 invalid_layout of a definition's layout (ADR-014
// L2), one error per offending place.
func layoutProblem(e *metadata.ErrInvalidLayout, err error) *problemError {
	fields := make([]problem.FieldError, len(e.Errors))
	for i, fe := range e.Errors {
		fields[i] = invalid("/definition"+fe.Path, fe.Code)
	}
	return &problemError{problem.InvalidLayout, fields, err}
}

// parseFormatLink reads the number_format field: null unpins, {id, version}
// pins. ok is false for any other shape: an id that is not a UUID, a version
// below 1 or not an integer, a missing member, an unknown member.
func parseFormatLink(raw json.RawMessage) (entitytypes.NumberFormatChange, bool) {
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return entitytypes.NumberFormatChange{Set: true}, true
	}
	var ref struct {
		ID      *string `json:"id"`
		Version *int    `json:"version"`
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(&ref) != nil || ref.ID == nil || ref.Version == nil || *ref.Version < 1 {
		return entitytypes.NumberFormatChange{}, false
	}
	id, err := uuid.Parse(*ref.ID)
	if err != nil {
		return entitytypes.NumberFormatChange{}, false
	}
	return entitytypes.NumberFormatChange{Set: true, Ref: &entitytypes.FormatRef{ID: id, Version: *ref.Version}}, true
}

// formatLinkProblem maps the two refusals of a format link to their 422. A
// format of another tenant and a made-up id are the same ErrFormatNotFound,
// so they get the same body (C8). The overlap names the clashing epoch's
// template, which is the tenant's own.
func formatLinkProblem(err error) *problemError {
	var overlap *entitytypes.OverlapError
	if errors.As(err, &overlap) {
		return &problemError{problem.NumberFormatOverlap, []problem.FieldError{invalid("/number_format", "overlap:"+overlap.Template)}, err}
	}
	return &problemError{problem.NumberFormatNotFound, []problem.FieldError{invalid("/number_format", "not_found")}, err}
}

// fieldTokenProblem is the 422 number_format_invalid of a publish whose
// linked format has a {field:<key>} token on a property that breaks an
// ADR-005 §3.4 rule. The pointer is the property in the published schema;
// the rule is required, immutable, enum or masked. Property keys match
// ^[a-z][a-z0-9_]{1,40}$, so the pointer needs no escaping.
func fieldTokenProblem(e *entitytypes.FieldTokenError, err error) *problemError {
	return &problemError{problem.NumberFormatInvalid,
		[]problem.FieldError{invalid("/definition/schema/properties/"+e.Field, e.Rule)}, err}
}

// secretProblem is the 422 config_secret_in_content. The response and the log
// name the path and the rule, never the value. The error's path is into the
// version's document, whose members are the request's definition members, but
// for number_format, which the request has beside definition.
func (h *handlers) secretProblem(ctx context.Context, e *entitytypes.SecretInContentError, err error) *problemError {
	ptr := e.Path
	if ptr != "/number_format" && !strings.HasPrefix(ptr, "/number_format/") {
		ptr = "/definition" + ptr
	}
	h.log.WarnContext(ctx, "entity type refused: secret in content",
		slog.String("code", string(problem.ConfigSecretInContent)), slog.String("path", ptr), slog.String("reason", e.Reason))
	return &problemError{problem.ConfigSecretInContent, []problem.FieldError{invalid(ptr, "secret")}, err}
}

// secretRequiredProblem is the 422 definition_secret_required: one error per
// required entry that names a marked property.
func (h *handlers) secretRequiredProblem(ctx context.Context, e *entitytypes.SecretRequiredError, err error) *problemError {
	fields := make([]problem.FieldError, len(e.Paths))
	for i, p := range e.Paths {
		fields[i] = invalid("/definition"+p, "secret_required")
	}
	h.log.WarnContext(ctx, "entity type refused: required secret property",
		slog.String("code", string(problem.DefinitionSecretRequired)), slog.Int("entries", len(e.Paths)))
	return &problemError{problem.DefinitionSecretRequired, fields, err}
}

func invalid(pointer, rule string) problem.FieldError {
	return problem.FieldError{Pointer: pointer, Rule: rule}
}

var errLayoutOnCreate = errors.New("server: a new entity type takes no layout")

// parseCreate validates the body and compiles the definition. Every failure
// is a 422 invalid_definition naming JSON pointers into the request.
func parseCreate(raw json.RawMessage, categoriesOn bool) (createRequest, *problemError) {
	var cr createRequest
	fields, fe := decodeBody(raw)
	if fe != nil {
		return cr, unprocessable(*fe)
	}
	var bad []problem.FieldError
	str := func(name string) (string, bool) {
		rawv, present := fields[name]
		if !present {
			bad = append(bad, invalid("/"+name, "required"))
			return "", false
		}
		var s string
		if err := json.Unmarshal(rawv, &s); err != nil {
			bad = append(bad, invalid("/"+name, "type"))
			return "", false
		}
		return s, true
	}
	if s, ok := str("key"); ok {
		cr.key = s
		if !keyPattern.MatchString(s) {
			bad = append(bad, invalid("/key", "pattern"))
		}
	}
	if s, ok := str("name"); ok {
		cr.name = s
		if n := utf8.RuneCountInString(s); n < 1 || n > maxNameRunes || !utf8.ValidString(s) {
			bad = append(bad, invalid("/name", "length"))
		}
	}
	if s, ok := str("number_prefix"); ok {
		cr.prefix = s
		if !prefixPattern.MatchString(s) {
			bad = append(bad, invalid("/number_prefix", "pattern"))
		}
	}
	mode, modeBad := parseNumberingMode(fields)
	if modeBad {
		bad = append(bad, invalid("/numbering_mode", "invalid"))
	}
	var def struct {
		Schema       json.RawMessage     `json:"schema"`
		FixedColumns map[string]string   `json:"fixed_columns"`
		States       metadata.StateModel `json:"states"`
		Layout       json.RawMessage     `json:"layout"`
		Categories   json.RawMessage     `json:"categories"`
	}
	defRaw, present := fields["definition"]
	defOK := false
	switch {
	case !present:
		bad = append(bad, invalid("/definition", "required"))
	case json.Unmarshal(defRaw, &def) != nil:
		bad = append(bad, invalid("/definition", "type"))
	default:
		defOK = true
	}
	// ADR-015 D12: the switch, before the definition is compiled. A create's
	// null is the same as absent.
	if defOK && hasCategories(def.Categories) && !categoriesOn {
		return cr, categoriesOff()
	}
	cr.def = metadata.Definition{Key: cr.key, Schema: def.Schema, NumberPrefix: cr.prefix, NumberingMode: mode, FixedColumns: def.FixedColumns, States: def.States}
	if hasCategories(def.Categories) {
		cr.def.Categories = def.Categories
	}
	// A value at a marked property is config_secret_in_content, ahead of the
	// generic compile errors (ADR-004 R6).
	if defOK {
		var secret *entitytypes.SecretInContentError
		if err := entitytypes.CheckSchemaSecrets(cr.def.Schema, cr.def.Categories); errors.As(err, &secret) {
			return cr, &problemError{problem.ConfigSecretInContent, nil, err}
		}
	}
	// Compile runs whenever the definition decoded, so one response lists the
	// field errors and the definition errors together. CheckStorable is the
	// write-only rule Compile cannot hold (TICK-1121); it runs first.
	if defOK {
		err := metadata.CheckStorable(cr.def.Schema, cr.def.Categories)
		if err == nil {
			_, err = metadata.CompileNew(cr.def)
		}
		if err != nil {
			var refused *metadata.RefusalError
			if errors.As(err, &refused) {
				return cr, refusalProblem(refused, "/definition", err)
			}
			var conflict *metadata.CategoryFieldConflictError
			if errors.As(err, &conflict) {
				return cr, categoryConflictProblem(conflict, err)
			}
			var ie *metadata.ErrInvalidDefinition
			if !errors.As(err, &ie) {
				return cr, &problemError{problem.InternalError, nil, err}
			}
			for _, path := range ie.Paths {
				if path != "/key" && path != "/number_prefix" && path != "/numbering_mode" {
					path = "/definition" + path
				}
				if !slices.ContainsFunc(bad, func(f problem.FieldError) bool { return f.Pointer == path }) {
					bad = append(bad, invalid(path, "invalid"))
				}
			}
		}
	}
	if len(bad) > 0 {
		return cr, unprocessable(bad...)
	}
	if def.Layout != nil && string(def.Layout) != "null" { // only a publish takes a layout
		return cr, &problemError{problem.InvalidLayout, []problem.FieldError{invalid("/definition/layout", "not_on_create")}, errLayoutOnCreate}
	}
	return cr, nil
}

// parseNumberingMode reads the optional numbering_mode field: the mode (empty
// when absent) and whether the field is present but not gaps or gapless.
func parseNumberingMode(fields map[string]json.RawMessage) (metadata.NumberingMode, bool) {
	raw, present := fields["numbering_mode"]
	if !present {
		return "", false
	}
	var m metadata.NumberingMode
	if json.Unmarshal(raw, &m) != nil || !m.Valid() {
		return "", true
	}
	return m, false
}

// refusalProblem maps a metadata refusal (ADR-006 D8) to its registered
// code, naming each path under prefix. An unknown code is an internal error:
// the metadata package and this switch are out of step.
func refusalProblem(r *metadata.RefusalError, prefix string, err error) *problemError {
	var code problem.Code
	switch r.Code {
	case metadata.RefusalFilterableNotTopLevel:
		code = problem.FilterableFieldNotTopLevel
	case metadata.RefusalFilterableTypeChange:
		code = problem.FilterableFieldTypeChange
	case metadata.RefusalSearchableNotAvailable:
		code = problem.SearchableNotAvailable
	default:
		return &problemError{problem.InternalError, nil, err}
	}
	fields := make([]problem.FieldError, len(r.Paths))
	for i, path := range r.Paths {
		fields[i] = invalid(prefix+path, r.Code)
	}
	return &problemError{code, fields, err}
}

func unprocessable(fields ...problem.FieldError) *problemError {
	return &problemError{problem.InvalidDefinition, fields, errors.New("invalid entity definition")}
}

// entityTypeResponse writes an EntityTypeVersion with the schema as the
// stored bytes. The generated response types encode through encoding/json,
// which compacts a json.RawMessage, so the body is assembled here.
type entityTypeResponse struct {
	status int
	v      *entitytypes.Version
	// backfill is the type's newest schema backfill job (ADR-009 D10); nil
	// leaves the member out. Only the current-version read sets it.
	backfill *entitytypes.BackfillStatus
	// formSchema is Compiled.FormSchema() of a type with categories (ADR-015
	// D11); nil leaves the member out. Only the current-version read sets it.
	formSchema json.RawMessage
}

func (r *entityTypeResponse) write(w http.ResponseWriter) error {
	v := r.v
	var b bytes.Buffer
	b.WriteByte('{')
	put := func(name string, val any) error {
		enc, err := json.Marshal(val)
		if err != nil {
			return err
		}
		if b.Len() > 1 {
			b.WriteByte(',')
		}
		b.WriteString(strconv.Quote(name))
		b.WriteByte(':')
		b.Write(enc)
		return nil
	}
	fixed := v.FixedColumns
	if fixed == nil {
		fixed = map[string]string{}
	}
	sum := hex.EncodeToString(v.SchemaSHA256[:])
	for _, f := range []struct {
		name string
		val  any
	}{
		{"key", v.Key}, {"name", v.Name}, {"number_prefix", v.NumberPrefix}, {"numbering_mode", v.NumberingMode}, {"version", v.Version}, {"current", v.Current},
		{"schema", v.Schema}, {"schema_sha256", sum}, {"fixed_columns", fixed}, {"states", v.States},
		{"compat", v.Compat}, {"number_format", numberFormatJSON(v.NumberFormat)}, {"layout", layoutJSON(v)}, {"published_at", v.PublishedAt.UTC()},
	} {
		if f.name == "schema" {
			// Verbatim: json.Marshal would compact it.
			if b.Len() > 1 {
				b.WriteByte(',')
			}
			b.WriteString(`"schema":`)
			b.Write(v.Schema)
			continue
		}
		if err := put(f.name, f.val); err != nil {
			return err
		}
	}
	// Verbatim, like schema. Both are absent, not null, on a type without categories.
	if v.Categories != nil {
		b.WriteString(`,"categories":`)
		b.Write(v.Categories)
	}
	if r.formSchema != nil {
		b.WriteString(`,"form_schema":`)
		b.Write(r.formSchema)
	}
	if r.backfill != nil {
		if err := put("backfill", backfillJSON(r.backfill)); err != nil {
			return err
		}
	}
	b.WriteByte('}')
	w.Header().Set("Content-Type", "application/json")
	if v.Current {
		w.Header().Set("ETag", etag(int64(v.Version)))
	}
	w.WriteHeader(r.status)
	_, err := b.WriteTo(w)
	return err
}

// layoutJSON is the layout member of a version: null for none (ADR-014 L1).
func layoutJSON(v *entitytypes.Version) any {
	if v.Layout == nil {
		return nil
	}
	return v.Layout
}

// backfillJSON is the backfill member of a version (ADR-009 D10).
func backfillJSON(b *entitytypes.BackfillStatus) api.BackfillStatus {
	return api.BackfillStatus{
		State: api.BackfillStatusState(b.State), TargetVersion: b.TargetVersion,
		Rewritten: b.Rewritten, Skipped: b.Skipped, Failed: b.Failed, Remaining: b.Remaining,
		StartedAt: utcPtr(b.StartedAt), FinishedAt: utcPtr(b.FinishedAt),
	}
}

func utcPtr(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := t.UTC()
	return &u
}

// numberFormatJSON is the number_format member of a version: null for the
// default numbering.
func numberFormatJSON(ref *entitytypes.FormatRef) any {
	if ref == nil {
		return nil
	}
	return map[string]any{"id": ref.ID, "version": ref.Version}
}

func (r *entityTypeResponse) VisitGetEntityTypeResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r *entityTypeResponse) VisitGetEntityTypeVersionResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r *entityTypeResponse) VisitPublishEntityTypeVersionResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r *entityTypeResponse) VisitCreateEntityTypeResponse(w http.ResponseWriter) error {
	return r.write(w)
}

var (
	_ api.GetEntityTypeResponseObject            = (*entityTypeResponse)(nil)
	_ api.GetEntityTypeVersionResponseObject     = (*entityTypeResponse)(nil)
	_ api.CreateEntityTypeResponseObject         = (*entityTypeResponse)(nil)
	_ api.PublishEntityTypeVersionResponseObject = (*entityTypeResponse)(nil)
)

// notFoundResponse is the 404 problem without `instance`: the same bytes for
// an unknown resource and another tenant's (D-3-10).
type notFoundResponse struct{ body []byte }

func (h *handlers) notFound(ctx context.Context) *notFoundResponse {
	b := h.reg.Body(ctx, problem.NotFound)
	b.Instance = ""
	out, _ := json.Marshal(b) // strings and ints cannot fail to marshal
	return &notFoundResponse{out}
}

func (r *notFoundResponse) write(w http.ResponseWriter) error {
	w.Header().Set("Content-Type", problem.ContentType)
	w.WriteHeader(http.StatusNotFound)
	_, err := w.Write(slices.Clone(r.body))
	return err
}

func (r *notFoundResponse) VisitPublishEntityTypeVersionResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r *notFoundResponse) VisitGetEntityTypeResponse(w http.ResponseWriter) error { return r.write(w) }
func (r *notFoundResponse) VisitListEntityTypeBackfillFailuresResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r *notFoundResponse) VisitGetEntityTypeVersionResponse(w http.ResponseWriter) error {
	return r.write(w)
}

var (
	_ api.GetEntityTypeResponseObject            = (*notFoundResponse)(nil)
	_ api.GetEntityTypeVersionResponseObject     = (*notFoundResponse)(nil)
	_ api.PublishEntityTypeVersionResponseObject = (*notFoundResponse)(nil)

	_ api.ListEntityTypeBackfillFailuresResponseObject = (*notFoundResponse)(nil)
)

// pointerErrors names each definition-relative path under /definition.
func pointerErrors(paths []string, code string) []problem.FieldError {
	out := make([]problem.FieldError, len(paths))
	for i, p := range paths {
		out[i] = invalid("/definition"+p, code)
	}
	return out
}

// externalAccessProblem is the 422 of a publish the tenant's external access
// settings refuse (ADR-017 D17, E1-6). external_unique_field points at the
// property; the first violation decides the code, and a requester gap
// points at the fixed columns.
func externalAccessProblem(e *entitytypes.ExternalAccessError, err error) *problemError {
	code := problem.ExternalRequesterMissing
	fields := make([]problem.FieldError, 0, len(e.Violations))
	for _, v := range e.Violations {
		switch v.Code {
		case externalaccess.CodeUniqueField:
			code = problem.ExternalUniqueField
			fields = append(fields, invalid("/definition/schema/properties/"+strings.NewReplacer("~", "~0", "/", "~1").Replace(v.Field), "external_unique_field"))
		default:
			fields = append(fields, invalid("/definition/fixed_columns", "external_requester_missing"))
		}
	}
	return &problemError{code, fields, err}
}
