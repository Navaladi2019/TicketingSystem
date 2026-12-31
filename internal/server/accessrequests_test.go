package server

// TICK-1422: the paths of the change-request and two-person routes that need
// no database. The routes themselves run against PostgreSQL in
// accessrequests_integration_test.go.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Navaladi2019/TicketingSystem/api"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/secrets"
	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/entitytypes"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/cursor"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
)

// changeRequestCalls calls every route of the two-person rule once.
func changeRequestCalls(ctx context.Context, h *handlers) map[string]func() error {
	return map[string]func() error{
		"file acl": func() error {
			_, err := h.CreateAccessChangeRequest(ctx, api.CreateAccessChangeRequestRequestObject{Key: "job"})
			return err
		},
		"file setting": func() error {
			_, err := h.CreateAccessSettingChangeRequest(ctx, api.CreateAccessSettingChangeRequestRequestObject{})
			return err
		},
		"approve": func() error {
			_, err := h.ApproveAccessChangeRequest(ctx, api.ApproveAccessChangeRequestRequestObject{Id: uuid.New()})
			return err
		},
		"reject": func() error {
			_, err := h.RejectAccessChangeRequest(ctx, api.RejectAccessChangeRequestRequestObject{Id: uuid.New()})
			return err
		},
		"withdraw": func() error {
			_, err := h.WithdrawAccessChangeRequest(ctx, api.WithdrawAccessChangeRequestRequestObject{Id: uuid.New()})
			return err
		},
		"get": func() error {
			_, err := h.GetAccessChangeRequest(ctx, api.GetAccessChangeRequestRequestObject{Id: uuid.New()})
			return err
		},
		"list": func() error {
			_, err := h.ListAccessChangeRequests(ctx, api.ListAccessChangeRequestsRequestObject{})
			return err
		},
		"get setting": func() error {
			_, err := h.GetTenantAccessTwoPerson(ctx, api.GetTenantAccessTwoPersonRequestObject{})
			return err
		},
		"put setting": func() error {
			_, err := h.PutTenantAccessTwoPerson(ctx, api.PutTenantAccessTwoPersonRequestObject{})
			return err
		},
	}
}

func TestTick1422RoutesFailWithoutACallerOrADatabase(t *testing.T) {
	t.Parallel()
	caller := identity.NewContext(t.Context(), identity.Principal{TenantID: uuid.New(), PrincipalID: uuid.New(), Kind: identity.PrincipalKindUser})
	closed, err := pgxpool.New(t.Context(), "postgres://u:p@127.0.0.1:1/nava")
	if err != nil {
		t.Fatal(err)
	}
	closed.Close()
	keys, err := cursor.NewKeyring("k1", cursor.Key{ID: "k1", Secret: make([]byte, 32)})
	if err != nil {
		t.Fatal(err)
	}
	for what, c := range map[string]struct {
		ctx context.Context
		h   *handlers
	}{
		"no caller":        {t.Context(), &handlers{log: slog.Default()}},
		"no database":      {caller, &handlers{log: slog.Default()}},
		"database is away": {caller, &handlers{log: slog.Default(), pool: closed, cursors: keys}},
	} {
		for route, call := range changeRequestCalls(c.ctx, c.h) {
			if err := call(); err == nil {
				t.Errorf("%s, %s: no error", what, route)
			}
		}
	}
	h := &handlers{log: slog.Default(), pool: closed}
	if _, err := h.ListAccessChangeRequests(caller, api.ListAccessChangeRequestsRequestObject{}); err == nil {
		t.Error("list without cursors: no error")
	}
	h.cursors = keys
	state, key, token := api.ListAccessChangeRequestsParamsState("open"), "", "not-a-cursor"
	for name, params := range map[string]api.ListAccessChangeRequestsParams{
		"unknown state": {State: &state}, "empty entity type": {EntityType: &key}, "bad cursor": {Cursor: &token},
	} {
		if _, err := h.ListAccessChangeRequests(caller, api.ListAccessChangeRequestsRequestObject{Params: params}); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

// A secret that the audit entry refused is named by its place in the request,
// and logged without its value.
func TestSecretRefusalsPointIntoTheRequest(t *testing.T) {
	t.Parallel()
	var logged bytes.Buffer
	h := &handlers{log: slog.New(slog.NewTextHandler(&logged, nil))}
	refused := func(path string) error {
		return fmt.Errorf("audit: %w", secrets.Check([]byte(`[{"op":"add","path":"`+path+`","value":"https://u:canary@h"}]`), nil, secrets.DomainConfig))
	}
	for _, tc := range []struct {
		got  error
		want string
	}{
		{h.changeRequestProblem(t.Context(), refused("/rules/policies/0/name")), "/document/policies/0/name"},
		{h.changeRequestProblem(t.Context(), refused("/masks/0/path")), "/masks/0/path"},
		{h.numberFormatError(t.Context(), refused("/fields/priority/high")), "/document/fields/priority/high"},
	} {
		pe, ok := errors.AsType[*problemError](tc.got)
		if !ok || pe.code != problem.ConfigSecretInContent || len(pe.fields) != 1 || pe.fields[0] != invalid(tc.want, "secret") {
			t.Errorf("got %+v, want %s at %s", tc.got, problem.ConfigSecretInContent, tc.want)
		}
	}
	if n := strings.Count(logged.String(), "secret in content"); n != 3 || strings.Contains(logged.String(), "canary") {
		t.Errorf("%d refusals logged, want 3 without the value: %s", n, logged.String())
	}
}

func TestTick1422ChangeRequestProblems(t *testing.T) {
	t.Parallel()
	h := &handlers{log: slog.Default()}
	unknown := errors.New("injected fault")
	if got := h.changeRequestProblem(t.Context(), unknown); !errors.Is(got, unknown) {
		t.Errorf("an unknown error became %v", got)
	}
	for _, err := range []error{
		&authz.InvalidPolicyError{Problems: []authz.Problem{{Pointer: "/rules/policies/0", Rule: authz.RuleValue}}},
		&entitytypes.MaskConflictError{Format: "f", Field: "note"},
		&entitytypes.FieldTokenError{Format: "f", Field: "note", Rule: entitytypes.RuleMasked},
		authz.ErrAIRunNotAccepted, authz.ErrForbidden, authz.ErrApproverNotUser, authz.ErrApproverClient, authz.ErrApproverIsRequester,
		authz.ErrApproverNotSeparate, authz.ErrRequesterNotUser, authz.ErrRequestExpired, authz.ErrRequestStale,
		authz.ErrRequestDecided, authz.ErrNotWidening,
	} {
		if got := h.changeRequestProblem(t.Context(), err); !errors.As(got, new(*problemError)) {
			t.Errorf("%v was not mapped: %v", err, got)
		}
	}
}

func TestTick1422RequestBodies(t *testing.T) {
	t.Parallel()
	for _, raw := range []string{`[]`, `{"ai_run_id": "x"}`, `{"other": 1}`, `{}`, `{"base_acl_version": "1"}`, `{"base_acl_version": -1}`} {
		if _, _, err := aclRequest(json.RawMessage(raw)); err == nil {
			t.Errorf("%s: accepted", raw)
		}
	}
	decided := time.Now()
	b := requestBodyOf(&authz.ChangeRequestView{ChangeRequest: authz.ChangeRequest{DecidedAt: &decided}})
	if b.Reasons == nil || b.EntityType != nil || b.DecidedAt == nil {
		t.Errorf("body = %+v", b)
	}
}

func TestTick1422GroupsBadQueryAndNoCursorKeys(t *testing.T) {
	t.Parallel()
	caller := identity.NewContext(t.Context(), identity.Principal{TenantID: uuid.New(), PrincipalID: uuid.New(), Kind: identity.PrincipalKindUser})
	closed, err := pgxpool.New(t.Context(), "postgres://u:p@127.0.0.1:1/nava")
	if err != nil {
		t.Fatal(err)
	}
	closed.Close()
	h := &handlers{log: slog.Default(), pool: closed}
	nul, token := "a\x00", "c"
	for name, params := range map[string]api.ListGroupsParams{"a NUL in q": {Q: &nul}, "a cursor without keys": {Cursor: &token}} {
		if _, err := h.ListGroups(caller, api.ListGroupsRequestObject{Params: params}); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}
