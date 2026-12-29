package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/api"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/secrets"
	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/entityactions"
	"github.com/Navaladi2019/TicketingSystem/internal/entityactions/actionstore"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/idempotency"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// Actions of a record type (P19-13, TICK-1645, ADR-019-A3): read and publish
// the type's action document. Tenant admin only, own tenant only. The admin
// check comes first in the one transaction, but for the claim of the
// Idempotency-Key.

// putActionsPattern is the mux pattern of putEntityTypeActions, which claims
// its Idempotency-Key in its own transaction, so that a refusal stores none.
const putActionsPattern = "PUT " + baseURL + "/api/v1/entity-types/{key}/actions"

type rawBodyKey struct{}

// withActionsBody keeps the exact body of a publish of actions in the request
// context: the document is stored, hashed and measured as it was sent, and the
// generated decoder drops the space around it. It must run before the strict
// JSON check, which reads the body too.
func withActionsBody(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Pattern != putActionsPattern {
			next.ServeHTTP(w, r)
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, idempotency.MaxBodySize))
		// What was read, and then the same error again, for the check that
		// answers it.
		r.Body = io.NopCloser(io.MultiReader(bytes.NewReader(body), errReader{err}))
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), rawBodyKey{}, body)))
	})
}

// errReader gives err, or the end when it is nil.
type errReader struct{ err error }

func (e errReader) Read([]byte) (int, error) {
	if e.err != nil {
		return 0, e.err
	}
	return 0, io.EOF
}

// refuseActionsBody answers a document that the strict JSON check refused, a
// repeated member or invalid UTF-8. It names the places and rules that
// entityactions.Parse gives, as for every other fault of a document.
func refuseActionsBody(reg *problem.Registry) func(http.ResponseWriter, *http.Request, problem.FieldError) {
	return func(w http.ResponseWriter, r *http.Request, fe problem.FieldError) {
		if body, ok := r.Context().Value(rawBodyKey{}).([]byte); ok {
			if _, ps := entityactions.Parse(body); len(ps) > 0 {
				reg.Write(w, r, problem.InvalidActions, actionProblems(ps)...)
				return
			}
		}
		reg.Write(w, r, problem.InvalidActions, fe)
	}
}

func actionProblems(ps []entityactions.Problem) []problem.FieldError {
	out := make([]problem.FieldError, len(ps))
	for i, p := range ps {
		out[i] = invalid(p.Pointer, p.Rule)
	}
	return out
}

// GetEntityTypeActions serves GET /api/v1/entity-types/{key}/actions.
func (h *handlers) GetEntityTypeActions(ctx context.Context, req api.GetEntityTypeActionsRequestObject) (api.GetEntityTypeActionsResponseObject, error) {
	v, err := h.readActions(ctx, req.Key, actionstore.Store{}.Newest)
	if errors.Is(err, actionstore.ErrNotFound) {
		return h.notFound(ctx), nil
	}
	if err != nil {
		return nil, err
	}
	return actionsResponse{v: v, tagged: true}, nil
}

// GetEntityTypeActionsVersion serves GET /api/v1/entity-types/{key}/actions/versions/{n}.
func (h *handlers) GetEntityTypeActionsVersion(ctx context.Context, req api.GetEntityTypeActionsVersionRequestObject) (api.GetEntityTypeActionsVersionResponseObject, error) {
	v, err := h.readActions(ctx, req.Key, func(ctx context.Context, tx pgx.Tx, key string) (*actionstore.Version, error) {
		n, err := strconv.ParseInt(req.N, 10, 32)
		if err != nil || n < 1 || strconv.FormatInt(n, 10) != req.N {
			return nil, actionstore.ErrNotFound
		}
		return actionstore.Store{}.Get(ctx, tx, key, int32(n))
	})
	if errors.Is(err, actionstore.ErrNotFound) {
		return h.notFound(ctx), nil
	}
	if err != nil {
		return nil, err
	}
	return actionsResponse{v: v}, nil
}

// readActions runs read as a tenant admin.
func (h *handlers) readActions(ctx context.Context, key string, read func(context.Context, pgx.Tx, string) (*actionstore.Version, error)) (*actionstore.Version, error) {
	p, ok := identity.FromContext(ctx)
	if !ok {
		return nil, errNoPrincipal
	}
	if h.pool == nil {
		return nil, notImplemented()
	}
	var v *actionstore.Version
	err := tenancy.InTenantTx(ctx, h.pool, p.TenantID, func(tx pgx.Tx) (err error) {
		if err = authz.RequireTenantAdminTx(ctx, tx, p); err != nil {
			return err
		}
		if impossibleKey(key) {
			return actionstore.ErrNotFound
		}
		v, err = read(ctx, tx, key)
		return err
	})
	if errors.Is(err, authz.ErrForbidden) {
		return nil, &problemError{problem.Forbidden, nil, err}
	}
	return v, err
}

// PutEntityTypeActions serves PUT /api/v1/entity-types/{key}/actions. With
// dry_run=true it makes every check and answers what the publish would, and
// writes nothing; the middleware claims no key for it.
func (h *handlers) PutEntityTypeActions(ctx context.Context, req api.PutEntityTypeActionsRequestObject) (api.PutEntityTypeActionsResponseObject, error) {
	p, ok := identity.FromContext(ctx)
	if !ok || p.PrincipalID == uuid.Nil {
		return nil, errNoPrincipal
	}
	if h.pool == nil {
		return nil, notImplemented()
	}
	document, ok := ctx.Value(rawBodyKey{}).([]byte)
	if !ok {
		return nil, errors.New("server: a publish of actions ran without withActionsBody")
	}
	trial := req.Params.DryRun != nil && *req.Params.DryRun
	var store actionstore.Store
	var resp publishedActionsResponse
	err := tenancy.InTenantTx(ctx, h.pool, p.TenantID, func(tx pgx.Tx) error {
		if !trial {
			b := &pgx.Batch{}
			if err := idempotency.QueueHold(ctx, tx, b); err != nil {
				return err
			}
			if err := idempotency.ResolveClaim(ctx, tx, tx.SendBatch(ctx, b).Close()); err != nil {
				return err
			}
		}
		if err := authz.RequireTenantAdminTx(ctx, tx, p); err != nil {
			return err
		}
		if impossibleKey(req.Key) {
			return actionstore.ErrNotFound
		}
		cur, err := store.Lock(ctx, tx, req.Key)
		if err != nil {
			return err
		}
		versions, ok := aclIfMatch(req.Params.IfMatch)
		if !ok {
			return errIfMatchRequired
		}
		if !contains(versions, cur.Version) {
			return &authz.ConflictError{Current: cur.Version}
		}
		pub, err := store.Publish(ctx, tx, cur, actionstore.Input{Document: document, By: p.PrincipalID, Trial: trial})
		if err != nil {
			return err
		}
		resp = publishedActionsResponse{pub: pub, trial: trial}
		if trial {
			return nil // nothing was written
		}
		// The key completes in this transaction, with the write (TICK-482).
		return idempotency.CompleteInTx(ctx, tx, resp.VisitPutEntityTypeActionsResponse)
	})
	var (
		conflict *authz.ConflictError
		bad      *actionstore.InvalidError
		secret   *secrets.ErrSecretInDiff
	)
	switch {
	case errors.Is(err, idempotency.ErrSettled):
		// The middleware answers from the key; this response is dropped.
		return settledActions{}, nil
	case errors.Is(err, authz.ErrForbidden):
		return nil, &problemError{problem.Forbidden, nil, err}
	case errors.Is(err, actionstore.ErrNotFound):
		return h.notFound(ctx), nil
	case errors.Is(err, errIfMatchRequired):
		return nil, &problemError{problem.IfMatchRequired, nil, err}
	case errors.As(err, &conflict):
		return h.versionConflict(ctx, int64(conflict.Current)), nil
	case errors.As(err, &bad):
		// Places and rules only: the document never reaches the log.
		h.log.WarnContext(ctx, "actions refused",
			slog.String("code", string(problem.InvalidActions)), slog.Int("problems", len(bad.Problems)))
		return nil, &problemError{problem.InvalidActions, actionProblems(bad.Problems), err}
	case errors.As(err, &secret):
		h.log.WarnContext(ctx, "actions refused: secret in content",
			slog.String("code", string(problem.ConfigSecretInContent)), slog.Any("secret", secret))
		return nil, &problemError{problem.ConfigSecretInContent, []problem.FieldError{invalid(string(secret.Path), "secret")}, err}
	case err != nil:
		return nil, err
	}
	msg := "actions published"
	if trial {
		msg = "actions trial run" // nothing was published
	}
	h.log.InfoContext(ctx, msg,
		slog.String("tenant_id", p.TenantID.String()), slog.String("entity_key", req.Key),
		slog.Int("version", resp.pub.Version), slog.Int("warnings", len(resp.pub.Warnings)))
	return resp, nil
}

// actionsResponse is a 200 with one version, its document byte for byte: the
// generated type would encode it again. tagged adds the ETag.
type actionsResponse struct {
	v      *actionstore.Version
	tagged bool
}

func (r actionsResponse) write(w http.ResponseWriter) error {
	rest, err := json.Marshal(struct {
		PublishedBy *uuid.UUID `json:"published_by"`
		PublishedAt time.Time  `json:"published_at"`
	}{r.v.PublishedBy, r.v.PublishedAt.UTC()})
	if err != nil {
		return err
	}
	var b bytes.Buffer
	b.WriteString(`{"version":` + strconv.Itoa(r.v.Version) + `,"document":`)
	b.Write(r.v.Document)
	b.WriteByte(',')
	b.Write(rest[1:])
	w.Header().Set("Content-Type", "application/json")
	if r.tagged {
		w.Header().Set("ETag", etag(int64(r.v.Version)))
	}
	w.WriteHeader(http.StatusOK)
	_, err = b.WriteTo(w)
	return err
}

func (r actionsResponse) VisitGetEntityTypeActionsResponse(w http.ResponseWriter) error {
	return r.write(w)
}

func (r actionsResponse) VisitGetEntityTypeActionsVersionResponse(w http.ResponseWriter) error {
	return r.write(w)
}

// publishedActionsResponse is the 200 of a publish or, with no ETag, a trial.
type publishedActionsResponse struct {
	pub   *actionstore.Published
	trial bool
}

func (r publishedActionsResponse) VisitPutEntityTypeActionsResponse(w http.ResponseWriter) error {
	type workflow struct {
		Key           string   `json:"key"`
		Version       int      `json:"version"`
		Current       bool     `json:"current"`
		ActionVersion int      `json:"action_version"`
		Steps         []string `json:"steps"`
	}
	type report struct {
		Workflows []workflow `json:"workflows"`
		Total     int        `json:"total"`
	}
	type warning struct {
		Pointer string `json:"pointer"`
		Rule    string `json:"rule"`
	}
	body := struct {
		Version  int       `json:"version"`
		Report   report    `json:"report"`
		Warnings []warning `json:"warnings"`
	}{r.pub.Version, report{[]workflow{}, r.pub.Report.Total}, []warning{}}
	for _, u := range r.pub.Report.Workflows {
		body.Report.Workflows = append(body.Report.Workflows, workflow(u))
	}
	for _, p := range r.pub.Warnings {
		body.Warnings = append(body.Warnings, warning(p))
	}
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "application/json")
	if !r.trial {
		w.Header().Set("ETag", etag(int64(r.pub.Version)))
	}
	w.WriteHeader(http.StatusOK)
	_, err = w.Write(b)
	return err
}

// settledActions stands for the answer the idempotency middleware gives
// instead of the handler's.
type settledActions struct{}

func (settledActions) VisitPutEntityTypeActionsResponse(http.ResponseWriter) error { return nil }

func (r *notFoundResponse) VisitGetEntityTypeActionsResponse(w http.ResponseWriter) error {
	return r.write(w)
}

func (r *notFoundResponse) VisitGetEntityTypeActionsVersionResponse(w http.ResponseWriter) error {
	return r.write(w)
}

func (r *notFoundResponse) VisitPutEntityTypeActionsResponse(w http.ResponseWriter) error {
	return r.write(w)
}

func (r *versionConflictResponse) VisitPutEntityTypeActionsResponse(w http.ResponseWriter) error {
	return r.VisitPatchRecordResponse(w)
}

var (
	_ api.GetEntityTypeActionsResponseObject        = actionsResponse{}
	_ api.GetEntityTypeActionsVersionResponseObject = actionsResponse{}
	_ api.PutEntityTypeActionsResponseObject        = publishedActionsResponse{}
	_ api.PutEntityTypeActionsResponseObject        = settledActions{}
	_ api.GetEntityTypeActionsResponseObject        = (*notFoundResponse)(nil)
	_ api.GetEntityTypeActionsVersionResponseObject = (*notFoundResponse)(nil)
	_ api.PutEntityTypeActionsResponseObject        = (*notFoundResponse)(nil)
	_ api.PutEntityTypeActionsResponseObject        = (*versionConflictResponse)(nil)
)
