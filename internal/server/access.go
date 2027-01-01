package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Navaladi2019/TicketingSystem/api"
	"github.com/Navaladi2019/TicketingSystem/internal/audit"
	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/entitytypes"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/idempotency"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
	"github.com/Navaladi2019/TicketingSystem/internal/records/pipeline"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// Access endpoints (PLAN-003 S10, P3-35): read and publish an entity type's
// ACL, and ask why a user can or cannot read a record. All three are tenant
// admin only (authz.RequireTenantAdminTx, first, inside the one transaction)
// and see their own tenant only.

// accessBody is the JSON of an AccessPolicy.
type accessBody struct {
	Version     int             `json:"version"`
	Rules       json.RawMessage `json:"rules"`
	Masks       []authz.Mask    `json:"masks"`
	PublishedBy *uuid.UUID      `json:"published_by"`
	PublishedAt time.Time       `json:"published_at"`
	Warnings    []warningBody   `json:"warnings,omitempty"`
}

// warningBody is one lint of a publish that was accepted.
type warningBody struct {
	Pointer string `json:"pointer"`
	Code    string `json:"code"`
}

// accessResponse is a 200 AccessPolicy with its ETag. warnings are the lints
// of a publish; a read has none.
type accessResponse struct {
	pub      *authz.Published
	warnings []authz.Warning
}

func (r accessResponse) write(w http.ResponseWriter) error {
	// Rules are always format 2: a stored format-1 version is converted on read
	// (D12), and a format-2 version reads back as published.
	rules, err := authz.Encode(r.pub.Document)
	if err != nil {
		return err
	}
	masks := r.pub.Masks
	if masks == nil {
		masks = []authz.Mask{}
	}
	body := accessBody{Version: r.pub.Version, Rules: rules, Masks: masks, PublishedBy: r.pub.PublishedBy, PublishedAt: r.pub.PublishedAt.UTC()}
	for _, wn := range r.warnings {
		body.Warnings = append(body.Warnings, warningBody{wn.Pointer, wn.Code})
	}
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("ETag", etag(int64(r.pub.Version)))
	w.WriteHeader(http.StatusOK)
	_, err = w.Write(b)
	return err
}

func (r accessResponse) VisitGetEntityTypeAccessResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r accessResponse) VisitPutEntityTypeAccessResponse(w http.ResponseWriter) error {
	return r.write(w)
}

var (
	_ api.GetEntityTypeAccessResponseObject = accessResponse{}
	_ api.PutEntityTypeAccessResponseObject = accessResponse{}
)

func (r *notFoundResponse) VisitGetEntityTypeAccessResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r *notFoundResponse) VisitPutEntityTypeAccessResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r *notFoundResponse) VisitExplainAccessResponse(w http.ResponseWriter) error { return r.write(w) }

func (r *versionConflictResponse) VisitPutEntityTypeAccessResponse(w http.ResponseWriter) error {
	return r.VisitPatchRecordResponse(w)
}

var (
	_ api.GetEntityTypeAccessResponseObject = (*notFoundResponse)(nil)
	_ api.PutEntityTypeAccessResponseObject = (*notFoundResponse)(nil)
	_ api.PutEntityTypeAccessResponseObject = (*versionConflictResponse)(nil)
	_ api.ExplainAccessResponseObject       = (*notFoundResponse)(nil)
)

// GetEntityTypeAccess serves GET /api/v1/entity-types/{key}/access.
func (h *handlers) GetEntityTypeAccess(ctx context.Context, req api.GetEntityTypeAccessRequestObject) (api.GetEntityTypeAccessResponseObject, error) {
	p, ok := identity.FromContext(ctx)
	if !ok {
		return nil, errNoPrincipal
	}
	if h.pool == nil {
		return nil, notImplemented()
	}
	var pub *authz.Published
	err := tenancy.InTenantTx(ctx, h.pool, p.TenantID, func(tx pgx.Tx) error {
		if err := authz.RequireTenantAdminTx(ctx, tx, p); err != nil {
			return err
		}
		if impossibleKey(req.Key) {
			return authz.ErrNoEntityType
		}
		var err error
		if pub, err = (authz.PolicyStore{}).Newest(ctx, tx, req.Key); err != nil {
			return err
		}
		if pub == nil {
			return authz.ErrNoEntityType // none published reads as missing
		}
		return nil
	})
	switch {
	case errors.Is(err, authz.ErrForbidden):
		return nil, &problemError{problem.Forbidden, nil, err}
	case errors.Is(err, authz.ErrNoEntityType):
		return h.notFound(ctx), nil
	case err != nil:
		return nil, err
	}
	return accessResponse{pub: pub}, nil
}

// aclIfMatch reads an If-Match header into the ACL versions it names. Unlike a
// record's, version 0 is a real value (the first publish is W/"0"), so a value
// that is not a version number names -1, which matches nothing. ok is false
// when the header is missing, empty or `*`.
func aclIfMatch(v *string) (versions []int, ok bool) {
	if v == nil || strings.TrimSpace(*v) == "" || strings.TrimSpace(*v) == "*" {
		return nil, false
	}
	for m := range strings.SplitSeq(*v, ",") {
		m = strings.Trim(strings.TrimPrefix(strings.TrimSpace(m), "W/"), `"`)
		n, err := strconv.Atoi(m)
		if err != nil || n < 0 || strconv.Itoa(n) != m {
			n = -1
		}
		versions = append(versions, n)
	}
	return versions, true
}

// accessPolicyError is a refused publish body.
type accessPolicyError struct{ problems []authz.Problem }

func (e *accessPolicyError) Error() string { return "invalid access policy" }

func (h *handlers) invalidPolicy(ctx context.Context, ps []authz.Problem) *problemError {
	fields := make([]problem.FieldError, len(ps))
	for i, pr := range ps {
		fields[i] = invalid(pr.Pointer, pr.Rule)
		if pr.Rule == authz.RuleDocumentTooLarge {
			fields[i].Detail = fmt.Sprintf("The %s exceed the platform's configured limit of %d bytes, measured on the stored form.", strings.TrimPrefix(pr.Pointer, "/"), h.aclLimit())
		}
	}
	// Pointers and rules only: the body never reaches the log.
	h.log.WarnContext(ctx, "access policy refused",
		slog.String("code", string(problem.InvalidAccessPolicy)), slog.Int("problems", len(ps)))
	return &problemError{problem.InvalidAccessPolicy, fields, errors.New("invalid access policy")}
}

// aclLimit is the byte limit on rules and on masks.
func (h *handlers) aclLimit() int {
	if h.aclMaxBytes > 0 {
		return h.aclMaxBytes
	}
	return authz.DefaultMaxDocumentBytes
}

// pgCheckProblem maps a 23514 from acl_versions to the 422 it stands for: the
// byte constraints to document_too_large, a check or trigger refusal with the
// JSON DETAIL of TICK-940 to its code and pointer. Any other 23514 is a 422
// with no pointer. The route checks first, so this is the backstop; it never
// answers 500.
func pgCheckProblem(err error) ([]authz.Problem, bool) {
	var pe *pgconn.PgError
	if !errors.As(err, &pe) || pe.Code != "23514" {
		return nil, false
	}
	switch pe.ConstraintName {
	case "acl_versions_bytes_rules_check":
		return []authz.Problem{{Pointer: "/rules", Rule: authz.RuleDocumentTooLarge}}, true
	case "acl_versions_bytes_masks_check":
		return []authz.Problem{{Pointer: "/masks", Rule: authz.RuleDocumentTooLarge}}, true
	}
	var d struct {
		Column  string `json:"column"`
		Code    string `json:"code"`
		Pointer string `json:"pointer"`
	}
	if json.Unmarshal([]byte(pe.Detail), &d) == nil && d.Code != "" && (d.Column == "rules" || d.Column == "masks") {
		return []authz.Problem{{Pointer: "/" + d.Column + d.Pointer, Rule: d.Code}}, true
	}
	return []authz.Problem{{Pointer: "", Rule: authz.RuleValue}}, true
}

// PutEntityTypeAccess serves PUT /api/v1/entity-types/{key}/access.
func (h *handlers) PutEntityTypeAccess(ctx context.Context, req api.PutEntityTypeAccessRequestObject) (api.PutEntityTypeAccessResponseObject, error) {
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
	store := authz.PolicyStore{}
	// A body may carry the definition publish that goes with the ACL change
	// (TICK-681); the ACL checks below see the body without it.
	raw, coupled, coupledErr := splitCoupled(raw)
	raw, aiErr := dropAIRun(raw)
	// The limit and every check that needs no database come before the
	// transaction opens: a refused body costs no connection (A1-2c).
	if problems := authz.CheckSize(raw, h.aclLimit()); len(problems) > 0 {
		return nil, h.invalidPolicy(ctx, problems)
	}
	var prep *authz.Prepared
	var resp accessResponse
	var coupledV *entitytypes.Version
	err := tenancy.InTenantTx(ctx, h.pool, p.TenantID, func(tx pgx.Tx) error {
		if err := authz.RequireTenantAdminTx(ctx, tx, p); err != nil {
			return err
		}
		// ADR-015 D12: after the admin check, before anything is compiled.
		if coupled != nil && coupled.def != nil && hasCategories(coupled.def.Categories) && !h.categoriesEnabled {
			return categoriesOff()
		}
		if impossibleKey(req.Key) {
			return authz.ErrNoEntityType
		}
		cur, err := store.Newest(ctx, tx, req.Key)
		if err != nil {
			return err
		}
		have := 0
		if cur != nil {
			have = cur.Version
		}
		versions, ok := aclIfMatch(req.Params.IfMatch)
		if !ok {
			return errIfMatchRequired
		}
		if !contains(versions, have) {
			return &authz.ConflictError{Current: have}
		}
		// The rest of the body checks, after the checks that come first in the
		// documented order (403, 404, 428, 412).
		var problems []authz.Problem
		if aiErr != nil {
			return aiErr
		}
		if coupledErr != nil {
			return coupledErr
		}
		if prep, problems = authz.Prepare(raw, h.aclLimit()); len(problems) > 0 {
			return &accessPolicyError{problems}
		}
		if problems, err = h.policyProblems(ctx, tx, req.Key, prep, coupled); err != nil {
			return err
		}
		if len(problems) > 0 {
			return &accessPolicyError{problems}
		}
		pub, err := store.PublishPrepared(ctx, tx, req.Key, have, authz.Publisher{Principal: &p.PrincipalID, Source: audit.SourceUser}, prep)
		if err != nil {
			return err
		}
		// The coupled definition publish and the §3.4 re-check run in this
		// transaction: a refusal rolls the ACL write back (TICK-681).
		if coupled != nil {
			var err error
			if coupledV, err = h.store.Publish(ctx, tx, p.TenantID, entitytypes.PublishInput{
				Key: req.Key, PublishedBy: p.PrincipalID, Definition: *coupled.def, ClearLayout: coupled.clearLayout, ClearCategories: coupled.clearCategories, NumberFormat: coupled.format,
			}); err != nil {
				return err
			}
		}
		if err := h.store.CheckMaskCoupling(ctx, tx, req.Key, prep.Document, prep.MaskList); err != nil {
			return err
		}
		resp = accessResponse{pub: pub, warnings: prep.Warnings}
		// The key completes in this transaction, with the write (TICK-482).
		return idempotency.CompleteInTx(ctx, tx, resp.VisitPutEntityTypeAccessResponse)
	})
	var (
		conflict *authz.ConflictError
		bad      *accessPolicyError
		masked   *entitytypes.MaskConflictError
		token    *entitytypes.FieldTokenError
	)
	switch {
	case errors.Is(err, authz.ErrForbidden):
		return nil, &problemError{problem.Forbidden, nil, err}
	case errors.Is(err, authz.ErrNoEntityType):
		return h.notFound(ctx), nil
	case errors.Is(err, errIfMatchRequired):
		return nil, &problemError{problem.IfMatchRequired, nil, err}
	case errors.As(err, &conflict):
		return h.versionConflict(ctx, int64(conflict.Current)), nil
	case errors.As(err, &bad):
		return nil, h.invalidPolicy(ctx, bad.problems)
	case errors.As(err, &masked):
		return nil, maskConflictProblem(masked, err)
	case errors.As(err, &token) && token.Rule == entitytypes.RuleMasked:
		return nil, maskConflictProblem(&entitytypes.MaskConflictError{Format: token.Format, Field: token.Field}, err)
	}
	if pe := h.definitionProblem(ctx, err); pe != nil {
		return nil, pe
	}
	if ps, ok := pgCheckProblem(err); ok {
		h.log.WarnContext(ctx, "access policy refused by the database backstop", slog.String("code", ps[0].Rule))
		return nil, h.invalidPolicy(ctx, ps)
	}
	if err != nil {
		return nil, err
	}
	for _, wn := range resp.warnings {
		h.log.WarnContext(ctx, "access policy lint", slog.String("code", wn.Code), slog.String("pointer", wn.Pointer),
			slog.String("tenant_id", p.TenantID.String()), slog.String("entity_key", req.Key))
	}
	if coupledV != nil {
		h.log.InfoContext(ctx, "entity type version published",
			slog.String("tenant_id", p.TenantID.String()), slog.String("entity_key", coupledV.Key),
			slog.Int("version", coupledV.Version), slog.String("compat", coupledV.Compat))
	}
	h.log.InfoContext(ctx, "access policy published",
		slog.String("tenant_id", p.TenantID.String()), slog.String("entity_key", req.Key),
		slog.Int("version", resp.pub.Version), slog.Int("policies", len(resp.pub.Document.Policies)), slog.Int("masks", len(resp.pub.Masks)))
	return resp, nil
}

// policyProblems is what a prepared policy names that the entity type's
// current definition or the tenant does not have. coupled is the definition
// publish of the same request, nil for none.
func (h *handlers) policyProblems(ctx context.Context, tx pgx.Tx, key string, prep *authz.Prepared, coupled *coupledPublish) ([]authz.Problem, error) {
	props, states, err := h.definitionNames(ctx, tx, key)
	if err != nil {
		return nil, err
	}
	if coupled != nil {
		// The state model this publish leaves current (ADR-010-A6 A6-3).
		states = coupled.def.States.States
	}
	problems := authz.CheckMaskFields(prep.MaskList, props)
	problems = append(problems, prep.CheckFields(props)...)
	problems = append(problems, prep.CheckTargets(states)...)
	scope, err := authz.NotInTenant(ctx, tx, prep.Refs)
	if err != nil {
		return nil, err
	}
	if prep.Format == 2 {
		for i := range scope {
			scope[i].Rule = authz.RuleForeignID
		}
		// SP-1e: no under leaf lists a unit and its ancestor.
		nested, err := authz.NestedUnderUnits(ctx, tx, prep.Refs)
		if err != nil {
			return nil, err
		}
		scope = append(scope, nested...)
	}
	return append(problems, scope...), nil
}

func contains(vs []int, v int) bool {
	return slices.Contains(vs, v)
}

// definitionNames lists what a publish body may name of the entity type's
// current definition: the top-level properties of its schema and its
// category fields, so an admin can mask one (ADR-015 D7) (the mask field
// check), and its states (the transition target check).
func (h *handlers) definitionNames(ctx context.Context, tx pgx.Tx, key string) (properties, states []string, err error) {
	v, err := h.store.GetCurrent(ctx, tx, key)
	if err != nil {
		return nil, nil, err
	}
	var doc struct {
		Properties map[string]json.RawMessage `json:"properties"`
	}
	if err := json.Unmarshal(v.Schema, &doc); err != nil {
		return nil, nil, fmt.Errorf("server: read schema properties: %w", err)
	}
	out := make([]string, 0, len(doc.Properties))
	for k := range doc.Properties {
		out = append(out, k)
	}
	if v.Categories != nil {
		var cats struct {
			Items map[string]struct {
				Properties map[string]json.RawMessage `json:"properties"`
			} `json:"items"`
		}
		if err := json.Unmarshal(v.Categories, &cats); err != nil {
			return nil, nil, fmt.Errorf("server: read category fields: %w", err)
		}
		for _, item := range cats.Items {
			for k := range item.Properties {
				if !slices.Contains(out, k) {
					out = append(out, k)
				}
			}
		}
	}
	return out, v.States.States, nil
}

// errExplainMasked is an explain request whose decision reads a field masked
// from the asking admin (ADR-012-A1 A1-10): 400 masked_field.
var errExplainMasked = errors.New("server: explain reads a field masked from the caller")

// ExplainAccess serves GET /api/v1/access/explain.
func (h *handlers) ExplainAccess(ctx context.Context, req api.ExplainAccessRequestObject) (api.ExplainAccessResponseObject, error) {
	p, ok := identity.FromContext(ctx)
	if !ok {
		return nil, errNoPrincipal
	}
	if h.pool == nil {
		return nil, notImplemented()
	}
	var ex authz.Explanation
	err := tenancy.InTenantTx(ctx, h.pool, p.TenantID, func(tx pgx.Tx) error {
		if err := authz.RequireTenantAdminTx(ctx, tx, p); err != nil {
			return err
		}
		recID, rerr := uuid.Parse(req.Params.Record)
		userID, uerr := uuid.Parse(req.Params.User)
		if impossibleKey(req.Params.Entity) || rerr != nil || uerr != nil {
			return pipeline.ErrNotFound
		}
		rec, err := pipeline.Get(ctx, tx, p.TenantID, recID)
		if err != nil {
			return err
		}
		if rec.EntityKey != req.Params.Entity {
			return pipeline.ErrNotFound
		}
		target, found, err := authz.PrincipalOf(ctx, tx, userID)
		if err != nil {
			return err
		}
		// No rule can name an app, so its id is answered as an unknown one.
		if !found || target.Kind == identity.PrincipalKindApp {
			return pipeline.ErrNotFound
		}
		pol, err := (authz.PolicyStore{}).Current(ctx, tx, req.Params.Entity)
		if err != nil {
			return err
		}
		// The computed category masks (ADR-015 D7), as the target's own
		// read applies them; the admin's own read of them decides what is
		// listed.
		if pol, err = authz.CategoryMasks(ctx, tx, h.store, pol, req.Params.Entity); err != nil {
			return err
		}
		row, err := pipeline.RowOf(ctx, tx, target, rec)
		if err != nil {
			return err
		}
		// The target's units and the record's closure answer, as its own
		// read would bind them (TICK-1034).
		if pol, err = authz.ResolveUnder(ctx, tx, pol, target, row); err != nil {
			return err
		}
		// A1-10: a decision that reads a field masked from the admin is not
		// given at all, so the explainer cannot be asked one bit at a time.
		def, _, err := h.store.Current(ctx, tx, req.Params.Entity)
		if err != nil {
			return err
		}
		if def == nil {
			return fmt.Errorf("server: explain %s: no definition", req.Params.Entity)
		}
		if authz.ReadsMaskedField(pol, p, target, row, def.FixedColumns()) {
			return errExplainMasked
		}
		ex = authz.Explain(pol, p, target, row)
		return nil
	})
	switch {
	case errors.Is(err, errExplainMasked):
		return nil, &problemError{problem.MaskedField, nil, err}
	case errors.Is(err, authz.ErrForbidden):
		return nil, &problemError{problem.Forbidden, nil, err}
	case errors.Is(err, pipeline.ErrNotFound):
		return h.notFound(ctx), nil
	case err != nil:
		return nil, err
	}
	out := api.AccessExplanation{AclVersion: ex.Version, Decision: api.AccessExplanationDecision("deny"), MaskedFields: ex.MaskedFields,
		Internal: &ex.Internal}
	if ex.Allow {
		out.Decision = "allow"
		out.RuleId = &ex.RuleID
		out.Policy = &ex.Policy
	}
	trace := make([]struct {
		Condition string `json:"condition"`
		Policy    string `json:"policy"`
		Value     bool   `json:"value"`
	}, len(ex.Trace))
	for i, t := range ex.Trace {
		trace[i].Condition, trace[i].Policy, trace[i].Value = t.Condition, t.Policy, t.Value
	}
	out.Trace = &trace
	invalid := make([]struct {
		Code    string `json:"code"`
		Pointer string `json:"pointer"`
		Policy  string `json:"policy"`
	}, len(ex.Invalid))
	for i, v := range ex.Invalid {
		invalid[i].Code, invalid[i].Pointer, invalid[i].Policy = v.Code, v.Pointer, v.Policy
	}
	out.Invalid = &invalid
	return api.ExplainAccess200JSONResponse(out), nil
}

// dropAIRun takes a null ai_run_id out of a publish body. A run cannot be
// checked until S56 (TICK-1432), so naming one is refused.
func dropAIRun(raw json.RawMessage) (json.RawMessage, error) {
	var top map[string]json.RawMessage
	if json.Unmarshal(raw, &top) != nil {
		return raw, nil
	}
	v, ok := top["ai_run_id"]
	if !ok {
		return raw, nil
	}
	if string(v) != "null" {
		return raw, &accessPolicyError{[]authz.Problem{{Pointer: "/ai_run_id", Rule: authz.RuleValue}}}
	}
	delete(top, "ai_run_id")
	rest, err := json.Marshal(top)
	if err != nil {
		return raw, err
	}
	return rest, nil
}

// coupledPublish is the definition publish a PUT access body may carry:
// `definition` and `number_format`, shaped as in POST .../versions.
type coupledPublish struct {
	def         *metadata.Definition
	clearLayout bool
	// clearCategories: the definition's categories are null (ADR-015 D6).
	clearCategories bool
	format          entitytypes.NumberFormatChange
}

// splitCoupled takes `definition` and `number_format` out of the body and
// returns the rest, which is the ACL body. A body with neither is returned
// as it is. A malformed body is left to authz.Prepare; a malformed
// definition or number_format returns the 422 to answer once the checks that
// come first have passed.
func splitCoupled(raw json.RawMessage) (json.RawMessage, *coupledPublish, error) {
	var top map[string]json.RawMessage
	if json.Unmarshal(raw, &top) != nil {
		return raw, nil, nil
	}
	defRaw, hasDef := top["definition"]
	fmtRaw, hasFmt := top["number_format"]
	if !hasDef && !hasFmt {
		return raw, nil, nil
	}
	if bad := duplicateTop(raw); bad != "" {
		return raw, nil, &accessPolicyError{[]authz.Problem{{Pointer: "/" + bad, Rule: authz.RuleDuplicate}}}
	}
	if !hasDef {
		return raw, nil, &accessPolicyError{[]authz.Problem{{Pointer: "/definition", Rule: authz.RuleRequired}}}
	}
	delete(top, "definition")
	delete(top, "number_format")
	rest, err := json.Marshal(top)
	if err != nil {
		return raw, nil, err
	}
	pr, perr := parsePublish(json.RawMessage(coupledBody(defRaw, fmtRaw, hasFmt)))
	if perr != nil {
		return raw, nil, perr
	}
	return rest, &coupledPublish{def: pr.def, clearLayout: pr.clearLayout, clearCategories: pr.clearCategories, format: pr.format}, nil
}

// coupledBody is the body of the equivalent POST .../versions.
func coupledBody(def, format json.RawMessage, hasFormat bool) []byte {
	out := []byte(`{"definition":`)
	out = append(out, def...)
	if hasFormat {
		out = append(out, `,"number_format":`...)
		out = append(out, format...)
	}
	return append(out, '}')
}

// duplicateTop names a top-level member that appears twice, "" if none.
func duplicateTop(raw []byte) string {
	dec := json.NewDecoder(bytes.NewReader(raw))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return ""
	}
	seen := map[string]bool{}
	for dec.More() {
		k, err := dec.Token()
		if err != nil {
			return ""
		}
		name, _ := k.(string)
		if seen[name] {
			return name
		}
		seen[name] = true
		var skip json.RawMessage
		if dec.Decode(&skip) != nil {
			return ""
		}
	}
	return ""
}

// maskConflictProblem is the 422 mask_conflicts_number_format: the pointer
// is the mask list, the rule names the field, and the detail the format and
// the fix (ADR-005 §3.4).
func maskConflictProblem(e *entitytypes.MaskConflictError, err error) *problemError {
	fe := invalid("/masks", "field:"+e.Field)
	fe.Detail = "The number format " + e.Format + " puts the field " + e.Field +
		" in every new number. Send a new definition version whose number_format drops the field in the same request, or remove the mask."
	return &problemError{problem.MaskConflictsNumberFormat, []problem.FieldError{fe}, err}
}
