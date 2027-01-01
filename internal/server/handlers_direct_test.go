package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strings"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/platform/config"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/telemetry"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Navaladi2019/TicketingSystem/api"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/export"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/read"
	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/cursor"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
	"github.com/Navaladi2019/TicketingSystem/internal/records/pipeline"
)

// The generated router never lets a request reach a handler without a
// principal or a configured database; these call the handlers directly, to
// prove each one fails closed on its own if that wiring is ever wrong.

type call struct {
	name string
	fn   func(ctx context.Context, h *handlers) (any, error)
}

func tenantCalls() []call {
	return []call{
		{"GetAIRun", func(ctx context.Context, h *handlers) (any, error) {
			return h.GetAIRun(ctx, api.GetAIRunRequestObject{Id: uuid.NewString()})
		}},
		{"ListAIRuns", func(ctx context.Context, h *handlers) (any, error) {
			return h.ListAIRuns(ctx, api.ListAIRunsRequestObject{})
		}},
		{"ListEntityTypes", func(ctx context.Context, h *handlers) (any, error) {
			return h.ListEntityTypes(ctx, api.ListEntityTypesRequestObject{})
		}},
		{"GetEntityType", func(ctx context.Context, h *handlers) (any, error) {
			return h.GetEntityType(ctx, api.GetEntityTypeRequestObject{Key: "incident"})
		}},
		{"ListEntityTypeBackfillFailures", func(ctx context.Context, h *handlers) (any, error) {
			return h.ListEntityTypeBackfillFailures(ctx, api.ListEntityTypeBackfillFailuresRequestObject{Key: "incident"})
		}},
		{"GetEntityTypeVersion", func(ctx context.Context, h *handlers) (any, error) {
			return h.GetEntityTypeVersion(ctx, api.GetEntityTypeVersionRequestObject{Key: "incident", N: 1})
		}},
		{"CreateEntityType", func(ctx context.Context, h *handlers) (any, error) {
			return h.CreateEntityType(ctx, api.CreateEntityTypeRequestObject{})
		}},
		{"PublishEntityTypeVersion", func(ctx context.Context, h *handlers) (any, error) {
			return h.PublishEntityTypeVersion(ctx, api.PublishEntityTypeVersionRequestObject{Key: "incident"})
		}},
		{"PublishWorkflowDefinitionVersion", func(ctx context.Context, h *handlers) (any, error) {
			return h.PublishWorkflowDefinitionVersion(ctx, api.PublishWorkflowDefinitionVersionRequestObject{Key: "triage"})
		}},
		{"GetWorkflowDefinition", func(ctx context.Context, h *handlers) (any, error) {
			return h.GetWorkflowDefinition(ctx, api.GetWorkflowDefinitionRequestObject{Key: "triage"})
		}},
		{"ListWorkflowDefinitions", func(ctx context.Context, h *handlers) (any, error) {
			return h.ListWorkflowDefinitions(ctx, api.ListWorkflowDefinitionsRequestObject{})
		}},
		{"ListWorkflowDefinitionVersions", func(ctx context.Context, h *handlers) (any, error) {
			return h.ListWorkflowDefinitionVersions(ctx, api.ListWorkflowDefinitionVersionsRequestObject{Key: "triage"})
		}},
		{"GetWorkflowDefinitionVersion", func(ctx context.Context, h *handlers) (any, error) {
			return h.GetWorkflowDefinitionVersion(ctx, api.GetWorkflowDefinitionVersionRequestObject{Key: "triage", N: 1})
		}},
		{"PutWorkflowDefinitionDraft", func(ctx context.Context, h *handlers) (any, error) {
			return h.PutWorkflowDefinitionDraft(ctx, api.PutWorkflowDefinitionDraftRequestObject{Key: "triage"})
		}},
		{"GetWorkflowDefinitionDraft", func(ctx context.Context, h *handlers) (any, error) {
			return h.GetWorkflowDefinitionDraft(ctx, api.GetWorkflowDefinitionDraftRequestObject{Key: "triage"})
		}},
		{"DeleteWorkflowDefinitionDraft", func(ctx context.Context, h *handlers) (any, error) {
			return h.DeleteWorkflowDefinitionDraft(ctx, api.DeleteWorkflowDefinitionDraftRequestObject{Key: "triage"})
		}},
		{"ListWorkflowStepTypes", func(ctx context.Context, h *handlers) (any, error) {
			return h.ListWorkflowStepTypes(ctx, api.ListWorkflowStepTypesRequestObject{})
		}},
		{"CheckWorkflowDefinitionDraft", func(ctx context.Context, h *handlers) (any, error) {
			return h.CheckWorkflowDefinitionDraft(ctx, api.CheckWorkflowDefinitionDraftRequestObject{Key: "triage"})
		}},
		{"PublishWorkflowDefinitionDraft", func(ctx context.Context, h *handlers) (any, error) {
			return h.PublishWorkflowDefinitionDraft(ctx, api.PublishWorkflowDefinitionDraftRequestObject{Key: "triage"})
		}},
		{"PutWorkflowDefinitionState", func(ctx context.Context, h *handlers) (any, error) {
			return h.PutWorkflowDefinitionState(ctx, api.PutWorkflowDefinitionStateRequestObject{Key: "triage"})
		}},
		{"CreateRecord", func(ctx context.Context, h *handlers) (any, error) {
			return h.CreateRecord(ctx, api.CreateRecordRequestObject{Entity: "incident"})
		}},
		// S18 number formats and the tenant time zone (TICK-896: these guards
		// were reached only through the router, never on their own).
		{"ListNumberFormats", func(ctx context.Context, h *handlers) (any, error) {
			return h.ListNumberFormats(ctx, api.ListNumberFormatsRequestObject{})
		}},
		{"GetNumberFormat", func(ctx context.Context, h *handlers) (any, error) {
			return h.GetNumberFormat(ctx, api.GetNumberFormatRequestObject{Id: uuid.NewString()})
		}},
		{"CreateNumberFormat", func(ctx context.Context, h *handlers) (any, error) {
			return h.CreateNumberFormat(ctx, api.CreateNumberFormatRequestObject{})
		}},
		{"PublishNumberFormatVersion", func(ctx context.Context, h *handlers) (any, error) {
			return h.PublishNumberFormatVersion(ctx, api.PublishNumberFormatVersionRequestObject{Id: uuid.NewString()})
		}},
		{"RepublishLinkedTypes", func(ctx context.Context, h *handlers) (any, error) {
			return h.RepublishLinkedTypes(ctx, api.RepublishLinkedTypesRequestObject{Id: uuid.NewString()})
		}},
		{"GetTenantTimeZone", func(ctx context.Context, h *handlers) (any, error) {
			return h.GetTenantTimeZone(ctx, api.GetTenantTimeZoneRequestObject{})
		}},
		{"PutTenantTimeZone", func(ctx context.Context, h *handlers) (any, error) {
			return h.PutTenantTimeZone(ctx, api.PutTenantTimeZoneRequestObject{})
		}},
		{"GetMyTimeZone", func(ctx context.Context, h *handlers) (any, error) {
			return h.GetMyTimeZone(ctx, api.GetMyTimeZoneRequestObject{})
		}},
		{"PutMyTimeZone", func(ctx context.Context, h *handlers) (any, error) {
			return h.PutMyTimeZone(ctx, api.PutMyTimeZoneRequestObject{})
		}},
		{"GetTenantDisplayName", func(ctx context.Context, h *handlers) (any, error) {
			return h.GetTenantDisplayName(ctx, api.GetTenantDisplayNameRequestObject{})
		}},
		{"PutTenantDisplayName", func(ctx context.Context, h *handlers) (any, error) {
			return h.PutTenantDisplayName(ctx, api.PutTenantDisplayNameRequestObject{})
		}},
		{"GetEmbeddingClient", func(ctx context.Context, h *handlers) (any, error) {
			return h.GetEmbeddingClient(ctx, api.GetEmbeddingClientRequestObject{ClientId: "kit-host"})
		}},
		{"PutEmbeddingClient", func(ctx context.Context, h *handlers) (any, error) {
			return h.PutEmbeddingClient(ctx, api.PutEmbeddingClientRequestObject{ClientId: "kit-host"})
		}},
		{"ListAIModels", func(ctx context.Context, h *handlers) (any, error) {
			return h.ListAIModels(ctx, api.ListAIModelsRequestObject{})
		}},
		{"CreateAIModel", func(ctx context.Context, h *handlers) (any, error) {
			return h.CreateAIModel(ctx, api.CreateAIModelRequestObject{})
		}},
		{"GetAIModel", func(ctx context.Context, h *handlers) (any, error) {
			return h.GetAIModel(ctx, api.GetAIModelRequestObject{})
		}},
		{"PutAIModel", func(ctx context.Context, h *handlers) (any, error) {
			return h.PutAIModel(ctx, api.PutAIModelRequestObject{})
		}},
		{"GetAIModelOptions", func(ctx context.Context, h *handlers) (any, error) {
			return h.GetAIModelOptions(ctx, api.GetAIModelOptionsRequestObject{})
		}},
		{"GetAISettings", func(ctx context.Context, h *handlers) (any, error) {
			return h.GetAISettings(ctx, api.GetAISettingsRequestObject{})
		}},
		{"PutAISettings", func(ctx context.Context, h *handlers) (any, error) {
			return h.PutAISettings(ctx, api.PutAISettingsRequestObject{})
		}},
		{"ListAdapters", func(ctx context.Context, h *handlers) (any, error) {
			return h.ListAdapters(ctx, api.ListAdaptersRequestObject{})
		}},
		{"PutAdapter", func(ctx context.Context, h *handlers) (any, error) {
			return h.PutAdapter(ctx, api.PutAdapterRequestObject{Key: "webhook.generic"})
		}},
		{"GetRecord", func(ctx context.Context, h *handlers) (any, error) {
			return h.GetRecord(ctx, api.GetRecordRequestObject{Entity: "incident", Id: uuid.NewString()})
		}},
		{"PatchRecord", func(ctx context.Context, h *handlers) (any, error) {
			return h.PatchRecord(ctx, api.PatchRecordRequestObject{Entity: "incident", Id: uuid.NewString()})
		}},
		{"GetRecordHistory", func(ctx context.Context, h *handlers) (any, error) {
			return h.GetRecordHistory(ctx, api.GetRecordHistoryRequestObject{Entity: "incident", Id: uuid.NewString()})
		}},
		{"ListRecordDecisions", func(ctx context.Context, h *handlers) (any, error) {
			return h.ListRecordDecisions(ctx, api.ListRecordDecisionsRequestObject{Entity: "incident", Id: uuid.NewString()})
		}},
		{"ListRecordRuns", func(ctx context.Context, h *handlers) (any, error) {
			return h.ListRecordRuns(ctx, api.ListRecordRunsRequestObject{Entity: "incident", Id: uuid.NewString()})
		}},
		{"GetWorkflowBoard", func(ctx context.Context, h *handlers) (any, error) {
			return h.GetWorkflowBoard(ctx, api.GetWorkflowBoardRequestObject{Key: "triage"})
		}},
		{"GetWorkflowRun", func(ctx context.Context, h *handlers) (any, error) {
			return h.GetWorkflowRun(ctx, api.GetWorkflowRunRequestObject{Id: uuid.NewString()})
		}},
		{"StopWorkflowRun", func(ctx context.Context, h *handlers) (any, error) {
			return h.StopWorkflowRun(ctx, api.StopWorkflowRunRequestObject{Id: uuid.NewString()})
		}},
		{"RetryWorkflowRun", func(ctx context.Context, h *handlers) (any, error) {
			return h.RetryWorkflowRun(ctx, api.RetryWorkflowRunRequestObject{Id: uuid.NewString()})
		}},
		{"AddRecordComment", func(ctx context.Context, h *handlers) (any, error) {
			return h.AddRecordComment(ctx, api.AddRecordCommentRequestObject{Entity: "incident", Id: uuid.NewString()})
		}},
		{"ListRecordComments", func(ctx context.Context, h *handlers) (any, error) {
			return h.ListRecordComments(ctx, api.ListRecordCommentsRequestObject{Entity: "incident", Id: uuid.NewString()})
		}},
		{"AddRecordLink", func(ctx context.Context, h *handlers) (any, error) {
			return h.AddRecordLink(ctx, api.AddRecordLinkRequestObject{Entity: "incident", Id: uuid.NewString()})
		}},
		{"ListRecordLinks", func(ctx context.Context, h *handlers) (any, error) {
			return h.ListRecordLinks(ctx, api.ListRecordLinksRequestObject{Entity: "incident", Id: uuid.NewString()})
		}},
	}
}

func principalCtx(t *testing.T) context.Context {
	t.Helper()
	return identity.NewContext(t.Context(), identity.Principal{TenantID: uuid.New(), PrincipalID: uuid.New(), Kind: identity.PrincipalKindUser})
}

func testHandlers(t *testing.T) *handlers {
	t.Helper()
	reg := mustRegistry(t)
	return &handlers{reg: reg, log: slog.New(slog.DiscardHandler)}
}

func mustRegistry(t *testing.T) *problem.Registry {
	t.Helper()
	data, err := api.Files.ReadFile("errors.yaml")
	if err != nil {
		t.Fatal(err)
	}
	reg, err := problem.LoadRegistry(data)
	if err != nil {
		t.Fatal(err)
	}
	return reg
}

func TestTenantHandlersRefuseWithoutAPrincipal(t *testing.T) {
	t.Parallel()
	for _, c := range tenantCalls() {
		for name, ctx := range map[string]context.Context{
			"no principal":  t.Context(),
			"nil principal": identity.NewContext(t.Context(), identity.Principal{TenantID: uuid.New(), Kind: identity.PrincipalKindUser}),
		} {
			// The entity-type endpoints need only the tenant; a nil principal id
			// is refused by the record endpoints alone, and by the pool check
			// elsewhere. Both must still fail, never succeed.
			resp, err := c.fn(ctx, testHandlers(t))
			if err == nil {
				t.Errorf("%s (%s): answered %v with a nil error", c.name, name, resp)
				continue
			}
			if name == "no principal" && !errors.Is(err, errNoPrincipal) {
				t.Errorf("%s: err = %v, want errNoPrincipal", c.name, err)
			}
		}
	}
}

func TestTenantHandlersAnswerNotImplementedWithoutADatabase(t *testing.T) {
	t.Parallel()
	for _, c := range tenantCalls() {
		_, err := c.fn(principalCtx(t), testHandlers(t))
		var pe *problemError
		if !errors.As(err, &pe) || pe.code != problem.NotImplemented || !errors.Is(err, errNotConfigured) {
			t.Errorf("%s: err = %v, want the not_implemented problem", c.name, err)
		}
	}
}

func TestRecordHandlersAnswerNotFoundForImpossibleKeysAndIDs(t *testing.T) {
	t.Parallel()
	// A lazy pool: nothing connects until a handler runs a query, and these
	// answer before any query.
	pool, err := pgxpool.New(t.Context(), "postgres://u:pw@127.0.0.1:1/db?sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	h := testHandlers(t)
	h.pool, h.pipe, h.cursors, h.audit, h.acl = pool, &pipeline.Pipeline{}, &cursor.Keyring{}, &read.Reader{}, authz.ACL{}
	ctx := principalCtx(t)
	long := strings.Repeat("a", maxKeyBytes+1)

	checks := map[string]func() (any, error){
		"create, key too long": func() (any, error) {
			return h.CreateRecord(ctx, api.CreateRecordRequestObject{Entity: long})
		},
		"create, NUL in key": func() (any, error) {
			return h.CreateRecord(ctx, api.CreateRecordRequestObject{Entity: "a\x00b"})
		},
		"get, key too long": func() (any, error) {
			return h.GetRecord(ctx, api.GetRecordRequestObject{Entity: long, Id: uuid.NewString()})
		},
		"get, bad id": func() (any, error) {
			return h.GetRecord(ctx, api.GetRecordRequestObject{Entity: "incident", Id: "not-a-uuid"})
		},
		"patch, bad id": func() (any, error) {
			return h.PatchRecord(ctx, api.PatchRecordRequestObject{Entity: "incident", Id: "not-a-uuid"})
		},
		"history, key too long": func() (any, error) {
			return h.GetRecordHistory(ctx, api.GetRecordHistoryRequestObject{Entity: long, Id: uuid.NewString()})
		},
		"decisions, key too long": func() (any, error) {
			return h.ListRecordDecisions(ctx, api.ListRecordDecisionsRequestObject{Entity: long, Id: uuid.NewString()})
		},
		"decisions, bad id": func() (any, error) {
			return h.ListRecordDecisions(ctx, api.ListRecordDecisionsRequestObject{Entity: "incident", Id: "x"})
		},
		"history, bad id": func() (any, error) {
			return h.GetRecordHistory(ctx, api.GetRecordHistoryRequestObject{Entity: "incident", Id: "x"})
		},
	}
	for name, fn := range checks {
		resp, err := fn()
		if err != nil || resp == nil {
			t.Errorf("%s: resp=%v err=%v, want the 404 problem response", name, resp, err)
		}
	}
}

func TestStaleErrorNamesTheCurrentVersion(t *testing.T) {
	t.Parallel()
	if got := (&staleError{current: 7}).Error(); got != "record is at version 7" {
		t.Fatalf("Error() = %q", got)
	}
}

func TestOnboardTenantRefusesWithoutOperatorContextOrBody(t *testing.T) {
	t.Parallel()
	h := testHandlers(t)
	if _, err := h.OnboardTenant(t.Context(), api.OnboardTenantRequestObject{}); !errors.Is(err, errNoPrincipal) {
		t.Fatalf("no operator context: err = %v", err)
	}
	h.onboarder = stubOnboarder{}
	ctx := context.WithValue(t.Context(), operatorCtxKey{}, operatorCall{})
	_, err := h.OnboardTenant(ctx, api.OnboardTenantRequestObject{})
	var pe *problemError
	if !errors.As(err, &pe) || pe.code != problem.ValidationFailed || len(pe.fields) != 1 || pe.fields[0].Pointer != "/body" {
		t.Fatalf("no body: err = %v, want validation_failed on /body", err)
	}
}

type stubOnboarder struct{ Onboarder }

func TestGetMeRefusesWithoutAPrincipal(t *testing.T) {
	t.Parallel()
	if _, err := testHandlers(t).GetMe(t.Context(), api.GetMeRequestObject{}); !errors.Is(err, errNoPrincipal) {
		t.Fatalf("err = %v, want errNoPrincipal", err)
	}
}

func TestHistoryRefusesCursorsThatDoNotDecode(t *testing.T) {
	t.Parallel()
	ring, err := cursor.NewKeyring("k1", cursor.Key{ID: "k1", Secret: []byte("0123456789abcdef0123456789abcdef")})
	if err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(t.Context(), "postgres://u:pw@127.0.0.1:1/db?sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	h := testHandlers(t)
	h.pool, h.cursors, h.audit, h.acl = pool, ring, &read.Reader{}, authz.ACL{}
	ctx := principalCtx(t)
	id := uuid.New()

	// A cursor signed for this very request, but whose position is garbage.
	claims, err := cursor.ClaimsFor(ctx, getRecordHistoryRoute, url.Values{"entity": {"incident"}, "id": {id.String()}})
	if err != nil {
		t.Fatal(err)
	}
	signedGarbage, err := ring.Encode(claims, []byte("not-a-position"))
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]string{"forged": "AAAA.BBBB", "signed, bad position": signedGarbage} {
		_, err := h.GetRecordHistory(ctx, api.GetRecordHistoryRequestObject{
			Entity: "incident", Id: id.String(), Params: api.GetRecordHistoryParams{Cursor: &c},
		})
		var pe *problemError
		if !errors.As(err, &pe) || pe.code != problem.InvalidCursor {
			t.Errorf("%s: err = %v, want invalid_cursor", name, err)
		}
	}
}

func TestNewHandlerRefusesMissingDependencies(t *testing.T) {
	t.Parallel()
	tel := newTelemetryForTest(t)
	if _, err := NewHandler(slog.New(slog.DiscardHandler), tel, nil, nilPaths{}); err == nil {
		t.Fatal("a nil resolver must be refused")
	}
}

type nilPaths struct{ identity.GroupPathReader }

func newTelemetryForTest(t *testing.T) *telemetry.Telemetry {
	t.Helper()
	tel, err := telemetry.New(t.Context(), config.Telemetry{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tel.Shutdown(t.Context()) })
	return tel
}

func TestCursorRoutesRefuseAPrincipalWithoutATenant(t *testing.T) {
	t.Parallel()
	ring, err := cursor.NewKeyring("k1", cursor.Key{ID: "k1", Secret: []byte("0123456789abcdef0123456789abcdef")})
	if err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(t.Context(), "postgres://u:pw@127.0.0.1:1/db?sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	h := testHandlers(t)
	h.pool, h.cursors, h.audit, h.acl = pool, ring, &read.Reader{}, authz.ACL{}
	// No tenant: the cursor claims cannot be built, so no query may run.
	ctx := identity.NewContext(t.Context(), identity.Principal{PrincipalID: uuid.New(), Kind: identity.PrincipalKindUser})

	if _, err := h.ListEntityTypes(ctx, api.ListEntityTypesRequestObject{}); !errors.Is(err, cursor.ErrNoPrincipal) {
		t.Errorf("ListEntityTypes: err = %v, want cursor.ErrNoPrincipal", err)
	}
	if _, err := h.GetRecordHistory(ctx, api.GetRecordHistoryRequestObject{Entity: "incident", Id: uuid.NewString()}); !errors.Is(err, cursor.ErrNoPrincipal) {
		t.Errorf("GetRecordHistory: err = %v, want cursor.ErrNoPrincipal", err)
	}
}

// The export reads the caller's field masks, so it needs the audit reader and
// the ACL as well as the pool and the exporter (TICK-1127).
func TestExportAuditEntriesAnswersNotImplementedWithoutAuditOrACL(t *testing.T) {
	t.Parallel()
	pool, err := pgxpool.New(t.Context(), "postgres://u:pw@127.0.0.1:1/db?sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	for name, set := range map[string]func(h *handlers){
		"audit nil": func(h *handlers) { h.acl = authz.ACL{} },
		"acl nil":   func(h *handlers) { h.audit = &read.Reader{} },
		"both nil":  func(*handlers) {},
	} {
		h := testHandlers(t)
		h.pool, h.exporter = pool, &export.Exporter{}
		set(h)
		_, err := h.ExportAuditEntries(principalCtx(t), api.ExportAuditEntriesRequestObject{})
		var pe *problemError
		if !errors.As(err, &pe) || pe.code != problem.NotImplemented || !errors.Is(err, errNotConfigured) {
			t.Errorf("%s: err = %v, want the not_implemented problem", name, err)
		}
	}
}

// The comment and link errors map to their registered problems (S12, D-3-23).
func TestCommentErrorMapsToProblems(t *testing.T) {
	t.Parallel()
	h := &handlers{}
	for name, tc := range map[string]struct {
		err  error
		want problem.Code
	}{
		"work note without internal": {authz.ErrForbidden, problem.Forbidden},
		"target missing or hidden":   {pipeline.ErrLinkTargetNotFound, problem.LinkTargetNotFound},
		"link exists":                {&pipeline.ErrLinkExists{}, problem.LinkExists},
		"validation":                 {&pipeline.ErrValidation{Fields: []metadata.FieldError{{Path: "/body", Code: "length"}}}, problem.RecordInvalid},
		"deadlock":                   {pipeline.ErrRetryable, problem.RetryLater},
	} {
		var pe *problemError
		if got := h.commentError(tc.err); !errors.As(got, &pe) || pe.code != tc.want {
			t.Errorf("%s: commentError = %v, want code %s", name, got, tc.want)
		}
	}
	other := errors.New("boom")
	if got := h.commentError(other); !errors.Is(got, other) {
		t.Errorf("an unmapped error = %v, want it unchanged (500)", got)
	}
}

func TestIsNotFoundCoversTheOneMissingRecord404(t *testing.T) {
	t.Parallel()
	for _, err := range []error{pipeline.ErrNotFound, authz.ErrNotVisible, fmt.Errorf("wrapped: %w", pipeline.ErrNotFound)} {
		if !isNotFound(err) {
			t.Errorf("isNotFound(%v) = false", err)
		}
	}
	if isNotFound(authz.ErrForbidden) || isNotFound(nil) {
		t.Error("a forbidden or nil error is not a 404")
	}
}

// A body that is not a JSON object is a 400 validation_failed, before
// If-Match and before any query (ADR-013-A1).
func TestPutMyTimeZoneRefusesABodyThatIsNotAnObject(t *testing.T) {
	t.Parallel()
	pool, err := pgxpool.New(t.Context(), "postgres://u:pw@127.0.0.1:1/db?sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	h := testHandlers(t)
	h.pool = pool
	for _, raw := range []string{"", "[1]", `"UTC"`, "null", "{"} {
		body := json.RawMessage(raw)
		req := api.PutMyTimeZoneRequestObject{Body: &body}
		_, err := h.PutMyTimeZone(principalCtx(t), req)
		var pe *problemError
		if !errors.As(err, &pe) || pe.code != problem.ValidationFailed {
			t.Errorf("body %q: err = %v, want validation_failed", raw, err)
		}
	}
}
