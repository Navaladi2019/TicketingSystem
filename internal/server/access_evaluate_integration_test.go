//go:build integration

// TICK-1421 (ADR-012-A1 A1-9): the access dry run, through the real handler
// against real PostgreSQL. Helpers are in access_integration_test.go,
// entitytypes_integration_test.go and entitytypes_categories_integration_test.go.

package server_test

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/authz/acltest"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
	"github.com/Navaladi2019/TicketingSystem/internal/server"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

const evaluatePath = accessPath + ":evaluate"

type evalBody struct {
	Problems []struct {
		Pointer string `json:"pointer"`
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"problems"`
	Classification *struct {
		Kind    string               `json:"kind"`
		Reasons []authz.ChangeReason `json:"reasons"`
	} `json:"classification"`
	Impact *authz.Impact `json:"impact"`
}

// evaluate sends a draft as tenant A's admin, with no Idempotency-Key, and
// wants a 200.
func (e *etEnv) evaluate(t *testing.T, body string) evalBody {
	t.Helper()
	rec := e.access(t, http.MethodPost, evaluatePath, "admin-a", "", "", body)
	if rec.Code != http.StatusOK {
		t.Fatalf("evaluate = %d: %s", rec.Code, rec.Body)
	}
	var b evalBody
	if err := json.Unmarshal(rec.Body.Bytes(), &b); err != nil {
		t.Fatal(err)
	}
	return b
}

// evalDraft is a request with one document policy per (ops, when) pair.
func evalDraft(masks string, opsWhen ...string) string {
	var ps []string
	for i := 0; i < len(opsWhen); i += 2 {
		ps = append(ps, fmt.Sprintf(`{"name":"p%d","ops":[%s],"when":%s}`, i/2, opsWhen[i], opsWhen[i+1]))
	}
	return `{"document":{"format":2,"conditions":[],"policies":[` + strings.Join(ps, ",") + `]},"masks":[` + masks + `]}`
}

func evalIn(groups ...uuid.UUID) string {
	return `{"member_of":{"groups":[` + uuidList(groups...) + `]}}`
}

// evalPeople adds groups HR and Managers to tenant A, with 3 users in HR
// only, 2 in Managers only and 4 in both, beside the 3 seeded users (in
// neither). It also adds who must not be counted: an integration and a
// tombstoned user, both in HR.
func (e *etEnv) evalPeople(t *testing.T) (hr, mgr uuid.UUID, both []uuid.UUID) {
	t.Helper()
	hr, mgr = uuid.New(), uuid.New()
	for i, g := range []uuid.UUID{hr, mgr} {
		e.superExec(t, "INSERT INTO groups (tenant_id, id, keycloak_group_id, path) VALUES ($1, $2, $3, $4)", e.a.id, g, fmt.Sprint("ev-", i), fmt.Sprintf("/t/%s/ev%d", e.a.id, i))
	}
	add := func(kind string, gone bool, groups ...uuid.UUID) uuid.UUID {
		id := uuid.New()
		e.superExec(t, `INSERT INTO principals (tenant_id, id, keycloak_user_id, enabled, federated_links, synced_at, kind, deleted_at)
			VALUES ($1, $2, $3, NOT $4, '[]', now(), $5, CASE WHEN $4 THEN now() END)`, e.a.id, id, id.String(), gone, kind)
		for _, g := range groups {
			e.superExec(t, "INSERT INTO group_members (tenant_id, group_id, principal_id) VALUES ($1, $2, $3)", e.a.id, g, id)
		}
		return id
	}
	for range 3 {
		add("user", false, hr)
	}
	for range 2 {
		add("user", false, mgr)
	}
	for range 4 {
		both = append(both, add("user", false, hr, mgr))
	}
	add("integration", false, hr)
	add("user", true, hr)
	return hr, mgr, both
}

// covers: evaluateEntityTypeAccess 200
func TestEvaluateAccessCountsOverlappingMembershipsExactly(t *testing.T) {
	e := newPatchEnv(t) // version 1: the three seeded users read and write everything
	hr, mgr, both := e.evalPeople(t)
	bothWhen := `{"all":[` + evalIn(hr) + `,` + evalIn(mgr) + `]}`

	got := e.evaluate(t, evalDraft("", `"read"`, bothWhen,
		`"write"`, `{"all":[`+evalIn(mgr)+`,{"cmp":{"column":"state","op":"eq","values":["new"]}}]}`,
		`"internal"`, `{"member_of":{"users":[`+uuidList(e.a.user.PrincipalID, both[0])+`]}}`))
	if len(got.Problems) != 0 || got.Classification == nil || got.Impact == nil {
		t.Fatalf("evaluation = %+v, want no problems, a classification and an impact", got)
	}
	if got.Classification.Kind != "widening" || len(got.Classification.Reasons) == 0 || !strings.HasPrefix(got.Classification.Reasons[0].Pointer, "/rules/policies/") {
		t.Errorf("classification = %+v, want widening with its reasons", got.Classification)
	}
	was := authz.OpCounts{All: 3, None: 9}
	want := map[string]authz.OpImpact{
		"read":       {Before: was, After: authz.OpCounts{All: 4, None: 8}},
		"write":      {Before: was, After: authz.OpCounts{Conditional: 6, None: 6}},
		"internal":   {Before: authz.OpCounts{None: 12}, After: authz.OpCounts{All: 2, None: 10}},
		"transition": {Before: authz.OpCounts{None: 12}, After: authz.OpCounts{None: 12}},
	}
	if got.Impact.Approximate || got.Impact.PrincipalsTotal != 12 || !reflect.DeepEqual(got.Impact.Ops, want) {
		t.Errorf("impact = %+v, want exact counts of 12 users: %+v", got.Impact, want)
	}

	// Two masks on one field combine: only who is in both groups reads it.
	mask := func(g uuid.UUID) string {
		s := `{"groups":[` + uuidList(g) + `]}`
		return `{"field":"note","read":` + s + `,"write":` + s + `}`
	}
	masks := e.evaluate(t, evalDraft(mask(hr)+`,`+mask(mgr), `"read"`, bothWhen)).Impact.Masks
	if want := []authz.MaskImpact{{Field: "note", Op: "read", After: authz.HiddenCount{HiddenFrom: 8}}, {Field: "note", Op: "write", After: authz.HiddenCount{HiddenFrom: 8}}}; !reflect.DeepEqual(masks, want) {
		t.Errorf("masks = %+v, want %+v", masks, want)
	}
}

// A user with a group no version names still holds a my_groups policy; a user
// with no group does not.
func TestEvaluateAccessMyGroupsNeedsAnyGroup(t *testing.T) {
	e := newPatchEnv(t) // the admin and the lookalike are in a group, the user in none
	got := e.evaluate(t, evalDraft("", `"read"`, `{"cmp":{"column":"assignment_group_id","op":"in","caller":"my_groups"}}`))
	if want := (authz.OpCounts{Conditional: 2, None: 1}); got.Impact == nil || got.Impact.Ops["read"].After != want {
		t.Errorf("evaluation = %+v, want read after %+v", got, want)
	}
}

func TestEvaluateAccessClassifiesInitialAndNarrowing(t *testing.T) {
	e := newPatchEnv(t)
	me := `{"member_of":{"users":[` + uuidList(e.a.admin.PrincipalID) + `]}}`
	if got := e.evaluate(t, evalDraft("", `"read"`, me)); got.Classification == nil || got.Classification.Kind != "narrowing" || got.Classification.Reasons == nil || len(got.Classification.Reasons) != 0 {
		t.Errorf("classification = %+v, want narrowing with an empty list of reasons", got.Classification)
	}
	e.noTestACL = true
	if r := e.do(t, http.MethodPost, "/api/v1/entity-types", "admin-a", "widget-a", etBody("widget", "WGT")); r.Code != http.StatusCreated {
		t.Fatalf("create widget = %d: %s", r.Code, r.Body)
	}
	rec := e.access(t, http.MethodPost, "/api/v1/entity-types/widget/access:evaluate", "admin-a", "", `W/"0"`, evalDraft("", `"read"`, me))
	var b evalBody
	if err := json.Unmarshal(rec.Body.Bytes(), &b); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("evaluate = %d: %s", rec.Code, rec.Body)
	}
	if b.Classification == nil || b.Classification.Kind != "initial" || b.Impact.Ops["read"] != (authz.OpImpact{Before: authz.OpCounts{None: 3}, After: authz.OpCounts{All: 1, None: 2}}) {
		t.Errorf("first version = %+v", b)
	}
}

// covers: evaluateEntityTypeAccess 400 403 404 412 422
func TestEvaluateAccessRefusals(t *testing.T) {
	e := newPatchEnv(t)
	ok := evalDraft("", `"read"`, evalIn(e.a.adminGroup))
	versions, entries := e.aclCounts(t)

	for _, tok := range []string{"user-a", "lookalike-a"} {
		wantProblem(t, e.access(t, http.MethodPost, evaluatePath, tok, "", "", ok), http.StatusForbidden, problem.Forbidden)
	}
	// Tenant A's type, asked for by tenant B's admin, is an unknown key.
	e.noTestACL = true
	if r := e.do(t, http.MethodPost, "/api/v1/entity-types", "admin-a", "widget-a", etBody("widget", "WGT")); r.Code != http.StatusCreated {
		t.Fatalf("create widget = %d: %s", r.Code, r.Body)
	}
	foreign := e.access(t, http.MethodPost, "/api/v1/entity-types/widget/access:evaluate", "admin-b", "", "", evalDraft(""))
	unknown := e.access(t, http.MethodPost, "/api/v1/entity-types/nothing/access:evaluate", "admin-b", "", "", evalDraft(""))
	wantProblem(t, foreign, http.StatusNotFound, problem.NotFound)
	if foreign.Body.String() != unknown.Body.String() {
		t.Errorf("another tenant's key differs from an unknown one: %s vs %s", foreign.Body, unknown.Body)
	}
	long := e.access(t, http.MethodPost, "/api/v1/entity-types/"+strings.Repeat("k", 80)+"/access:evaluate", "admin-a", "", "", ok)
	wantProblem(t, long, http.StatusNotFound, problem.NotFound)

	stale := e.access(t, http.MethodPost, evaluatePath, "admin-a", "", `W/"0"`, ok)
	wantProblem(t, stale, http.StatusPreconditionFailed, problem.VersionConflict)
	if stale.Header().Get("ETag") != `W/"1"` {
		t.Errorf("412 ETag = %q, want the current one", stale.Header().Get("ETag"))
	}
	for _, match := range []string{"", "*", `W/"1"`} {
		if rec := e.access(t, http.MethodPost, evaluatePath, "admin-a", "", match, ok); rec.Code != http.StatusOK {
			t.Errorf("If-Match %q = %d: %s", match, rec.Code, rec.Body)
		}
	}

	explain := strings.Replace(ok, `"masks"`, `"explain":{"record_id":"`+uuid.NewString()+`"},"masks"`, 1)
	wantProblem(t, e.access(t, http.MethodPost, evaluatePath, "admin-a", "", "", explain), http.StatusBadRequest, problem.UnknownField)
	wantProblem(t, e.access(t, http.MethodPost, evaluatePath, "admin-a", "", "", `[]`), http.StatusBadRequest, problem.ValidationFailed)
	wantProblem(t, e.access(t, http.MethodPost, evaluatePath, "admin-a", "", "", `{"masks":[],"masks":[]}`), http.StatusUnprocessableEntity, problem.InvalidAccessPolicy)

	if v, n := e.aclCounts(t); v != versions || n != entries {
		t.Errorf("acl versions %d -> %d, audit entries %d -> %d: a dry run wrote", versions, v, entries, n)
	}
}

func TestEvaluateAccessReportsProblems(t *testing.T) {
	e := newPatchEnv(t)
	admins := evalIn(e.a.adminGroup)
	for name, tc := range map[string]struct{ body, want string }{
		"another tenant's group": {evalDraft("", `"read"`, evalIn(e.a.adminGroup, e.b.adminGroup)), "/policies/0/when/member_of/groups/1 foreign_id"},
		"another tenant's user in a mask": {evalDraft(`{"field":"note","read":{"users":[`+uuidList(e.b.user.PrincipalID)+`]},"write":{}}`, `"read"`, admins),
			"/masks/0/read/users/0 foreign_id"},
		"unresolved ref":        {evalDraft("", `"read"`, `{"ref":"gone"}`), "/policies/0/when/ref unresolved_ref"},
		"unknown mask field":    {evalDraft(`{"field":"nope","read":{},"write":{}}`, `"read"`, admins), "/masks/0/field field"},
		"no document":           {`{"masks":[]}`, " required"},
		"a format-1 document":   {`{"document":[]}`, " type"},
		"a document of no type": {`{"document":null}`, " type"},
	} {
		t.Run(name, func(t *testing.T) {
			got := e.evaluate(t, tc.body)
			if len(got.Problems) != 1 || got.Problems[0].Pointer+" "+got.Problems[0].Code != tc.want || got.Problems[0].Message == "" {
				t.Errorf("problems = %+v, want %q", got.Problems, tc.want)
			}
			if got.Classification != nil || got.Impact != nil {
				t.Errorf("a draft with problems has classification %+v and impact %+v, want neither", got.Classification, got.Impact)
			}
		})
	}
	big := e.evaluate(t, evalDraft("", `"read"`, `{"cmp":{"column":"state","op":"in","values":["`+strings.Repeat("x", authz.DefaultMaxDocumentBytes)+`"]}}`))
	if len(big.Problems) != 1 || big.Problems[0].Pointer != "" || big.Problems[0].Code != authz.RuleDocumentTooLarge {
		t.Errorf("a document over the limit: problems = %+v", big.Problems)
	}
}

// The mask the publish would refuse because the number format prints the
// field is a problem here too.
func TestEvaluateAccessReportsAMaskTheNumberFormatUses(t *testing.T) {
	e := newMaskFmtEnv(t)
	rec := e.access(t, http.MethodPost, e.path+":evaluate", "admin-a", "", "", evalDraft(e.mask("branch"), `"read"`, evalIn(e.a.adminGroup)))
	var got evalBody
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("evaluate = %d: %s", rec.Code, rec.Body)
	}
	if len(got.Problems) != 1 || got.Problems[0].Pointer != "/masks" || got.Problems[0].Code != string(problem.MaskConflictsNumberFormat) {
		t.Errorf("problems = %+v, want mask_conflicts_number_format at /masks", got.Problems)
	}
}

func TestEvaluateAccessAboveTheCapCountsPerGroup(t *testing.T) {
	e := newPatchEnvWith(t, server.WithImpactSets(2)) // HR only, Managers only and both are 3 sets; the seeded users are named
	hr, mgr, _ := e.evalPeople(t)
	draft := evalDraft("", `"read"`, evalIn(hr), `"write"`, `{"all":[`+evalIn(hr)+`,`+evalIn(mgr)+`]}`)
	got := e.evaluate(t, draft).Impact
	if got == nil || !got.Approximate || got.PrincipalsTotal != 12 {
		t.Fatalf("impact = %+v, want approximate, of 12 users", got)
	}
	// HR has 7 members and Managers 6: the 4 in both count in each.
	if w := (authz.OpCounts{All: 7, None: 9}); got.Ops["read"].After != w {
		t.Errorf("read after = %+v, want %+v", got.Ops["read"].After, w)
	}
	if w := (authz.OpCounts{None: 16}); got.Ops["write"].After != w {
		t.Errorf("write after = %+v, want %+v", got.Ops["write"].After, w)
	}
	// One set fewer is within the cap.
	if one := e.evaluate(t, evalDraft("", `"read"`, evalIn(hr))).Impact; one.Approximate || one.Ops["read"].After != (authz.OpCounts{All: 7, None: 5}) {
		t.Errorf("one named group = %+v, want exact", one)
	}
}

// ADR-015 D7: hiding the category hides its fields, and the counts say so.
func TestEvaluateAccessCountsComputedCategoryMasks(t *testing.T) {
	e := newETEnvWith(t, server.WithCategoriesEnabled(true))
	e.noTestACL = true
	if r := e.do(t, http.MethodPost, "/api/v1/entity-types", "admin-a", "cat-a", evalCategoryType); r.Code != http.StatusCreated {
		t.Fatalf("create = %d: %s", r.Code, r.Body)
	}
	admins := `{"groups":[` + uuidList(e.a.adminGroup) + `]}`
	mask := `{"field":"category","read":` + admins + `,"write":` + admins + `}`
	rec := e.access(t, http.MethodPost, "/api/v1/entity-types/catjob/access:evaluate", "admin-a", "", "", evalDraft(mask, `"read"`, evalIn(e.a.adminGroup)))
	var b evalBody
	if err := json.Unmarshal(rec.Body.Bytes(), &b); err != nil || rec.Code != http.StatusOK || b.Impact == nil {
		t.Fatalf("evaluate = %d: %s", rec.Code, rec.Body)
	}
	var want []authz.MaskImpact
	for _, f := range []string{"app_name", "category", "device_model"} {
		for _, op := range []string{"read", "write"} {
			want = append(want, authz.MaskImpact{Field: f, Op: op, After: authz.HiddenCount{HiddenFrom: 2}})
		}
	}
	if !reflect.DeepEqual(b.Impact.Masks, want) {
		t.Errorf("masks = %+v, want the category and both its fields hidden from 2: %+v", b.Impact.Masks, want)
	}
}

const evalCategoryType = `{"key":"catjob","name":"Cat job","number_prefix":"CTJ","definition":{
	"schema":{"$schema":"https://json-schema.org/draft/2020-12/schema","type":"object","additionalProperties":false,"required":["state"],"properties":{
		"state":{"type":"string","enum":["new","closed"],"default":"new"},"category":{"type":"string","enum":["hardware","software"]}}},
	"fixed_columns":{"state":"state"},
	"states":{"initial":"new","states":["new","closed"],"transitions":[{"from":"new","to":"closed"}]},
	"categories":{"format":1,"field":"category","items":{"hardware":{"properties":{"device_model":{"type":"string"}}},"software":{"properties":{"app_name":{"type":"string"}}}}}}}`

// stmtTracer keeps every statement sent, alone or in a batch.
type stmtTracer struct {
	mu  sync.Mutex
	sql []string
}

func (s *stmtTracer) add(sql string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sql = append(s.sql, sql)
}

func (s *stmtTracer) TraceQueryStart(ctx context.Context, _ *pgx.Conn, d pgx.TraceQueryStartData) context.Context {
	s.add(d.SQL)
	return ctx
}
func (s *stmtTracer) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

func (s *stmtTracer) TraceBatchStart(ctx context.Context, _ *pgx.Conn, d pgx.TraceBatchStartData) context.Context {
	for _, q := range d.Batch.QueuedQueries {
		s.add(q.SQL)
	}
	return ctx
}
func (s *stmtTracer) TraceBatchQuery(context.Context, *pgx.Conn, pgx.TraceBatchQueryData) {}
func (s *stmtTracer) TraceBatchEnd(context.Context, *pgx.Conn, pgx.TraceBatchEndData)     {}

var (
	evalForbidden = regexp.MustCompile(`(?i)\b(records|record_shares|comments|rfv_\w+|idempotency_keys)\b`)
	evalWrites    = regexp.MustCompile(`(?i)\b(INSERT|UPDATE|DELETE|MERGE|COPY|TRUNCATE|CREATE|LOCK)\b`)
)

func TestEvaluateAccessReadsNoRecordAndWritesNothing(t *testing.T) {
	e := newPatchEnv(t)
	hr, mgr, _ := e.evalPeople(t)
	e.mustCreateRec(t, "user-a", "job", "c1", `{"short_description": "secret value", "note": "secret value"}`)
	tr := &stmtTracer{}
	cfg := e.pool.Config().Copy()
	cfg.ConnConfig.Tracer = tr
	pool, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)

	for name, opt := range map[string]server.Option{"exact": server.WithImpactSets(0), "approximate": server.WithImpactSets(1)} {
		h, err := newTestHandler(slog.New(slog.DiscardHandler), e.tel, e.tokens, stubPaths{},
			server.WithPool(pool), server.WithAllocatorPool(etAllocPool(t, pool)), opt)
		if err != nil {
			t.Fatal(err)
		}
		tr.sql = nil
		mask := `{"groups":[` + uuidList(hr) + `]}`
		// Every kind of leaf, a key sent by mistake, a mask and a named user.
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, evaluatePath, strings.NewReader(evalDraft(`{"field":"note","read":`+mask+`,"write":`+mask+`}`,
			`"read"`, `{"any":[`+evalIn(hr, mgr)+`,{"shared":true},{"under":{"of":"caller"}},{"cmp":{"column":"requester_id","op":"eq","caller":"self"}}]}`,
			`"write"`, `{"member_of":{"users":[`+uuidList(e.a.user.PrincipalID)+`]}}`)))
		req.Header.Set("Authorization", "Bearer admin-a")
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", "ignored")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"approximate":`+fmt.Sprint(name == "approximate")) {
			t.Fatalf("%s: evaluate = %d: %s", name, rec.Code, rec.Body)
		}
		if strings.Contains(rec.Body.String(), "secret value") {
			t.Errorf("%s: the answer holds a record's value: %s", name, rec.Body)
		}
		all := strings.Join(tr.sql, "\n")
		if !strings.Contains(all, "group_members") || !strings.Contains(all, "acl_versions") {
			t.Fatalf("%s: the tracer did not see the call's statements:\n%s", name, all)
		}
		for _, sql := range tr.sql {
			if evalForbidden.MatchString(sql) || evalWrites.MatchString(sql) {
				t.Errorf("%s: the dry run sent %s", name, sql)
			}
		}
	}
}

// The counts stay inside the tenant: the fold run in tenant A's transaction
// for a policy naming tenant B's group and user counts none of them. It runs as
// the superuser, which row-level security does not hold, so the statements'
// own tenant predicates are what is tested.
func TestImpactCountsOnlyTheTransactionsTenant(t *testing.T) {
	e := newPatchEnv(t)
	rule := acltest.AllowGroups(e.b.adminGroup)
	rule.Who.Users = []uuid.UUID{e.b.user.PrincipalID}
	su, cfg := etSuperConfig(t), e.pool.Config().Copy()
	cfg.ConnConfig.User, cfg.ConnConfig.Password = su.User, su.Password
	super, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(super.Close)
	// A disabled user keeps their memberships and is still counted.
	if tag, err := super.Exec(t.Context(), `UPDATE principals SET enabled = false WHERE tenant_id = $1 AND id = $2`, e.b.id, e.b.user.PrincipalID); err != nil || tag.RowsAffected() != 1 {
		t.Fatalf("disable a user: %v, %v", tag, err)
	}
	e.publishACL(t, e.b.id, "job", rule)
	var b *authz.Published
	if err := tenancy.InTenantTx(t.Context(), e.pool, e.b.id, func(tx pgx.Tx) (err error) {
		b, err = authz.PolicyStore{}.Newest(t.Context(), tx, "job")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	for tenant, want := range map[uuid.UUID]authz.OpCounts{e.a.id: {None: 3}, e.b.id: {All: 2, None: 1}} {
		if err := tenancy.InTenantTx(t.Context(), super, tenant, func(tx pgx.Tx) error {
			for _, maxSets := range []int{0, 1} { // the exact statements, then the per-group ones
				sets, err := authz.ReadImpactSets(t.Context(), tx, nil, b.Policy("job"), maxSets)
				if err != nil {
					return err
				}
				got, err := sets.Fold(t.Context())
				if err != nil {
					return err
				}
				if got.PrincipalsTotal != 3 || got.Ops["read"].After != want {
					t.Errorf("tenant %s, cap %d: impact = %+v, want read %+v of 3", tenant, maxSets, got, want)
				}
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
}
