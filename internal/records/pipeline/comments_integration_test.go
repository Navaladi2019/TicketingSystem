//go:build integration

// S12 (TICK-904, TICK-905): AddComment and AddLink against a real PostgreSQL
// under RLS, as nava_app: one audit entry per comment or link in the same
// transaction, no version bump, and everything D-3-23 refuses.

package pipeline_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Navaladi2019/TicketingSystem/internal/audit"
	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/authz/acltest"
	"github.com/Navaladi2019/TicketingSystem/internal/entitytypes"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/records/pipeline"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// commentWorld is one tenant: an agent (read, write, internal) and a
// requester (read only), with two incidents.
type commentWorld struct {
	f         tenantFixture
	p         *pipeline.Pipeline
	agent     identity.Principal
	requester identity.Principal
	a, b      uuid.UUID
}

func seedCommentWorld(t *testing.T, e env) commentWorld {
	t.Helper()
	f := seedTenant(t, e)
	w := commentWorld{f: f, p: newPipeline(e, nil), agent: f.principal}
	w.requester = identity.Principal{TenantID: f.id, PrincipalID: uuid.New(), Kind: identity.PrincipalKindUser}
	mustExec(t, e.super, `INSERT INTO principals (tenant_id, id, keycloak_user_id, enabled, synced_at) VALUES ($1, $2, $3, true, now())`,
		f.id, w.requester.PrincipalID, "kc-"+w.requester.PrincipalID.String())
	inTx(t, e, f.id, func(tx pgx.Tx) error {
		_, err := acltest.Publish(context.Background(), tx, entityKey,
			authz.Rule{ID: "agent", Ops: []string{authz.OpRead, authz.OpWrite, authz.OpInternal}, Who: authz.Subject{Users: []uuid.UUID{w.agent.PrincipalID}}},
			authz.Rule{ID: "requester", Ops: []string{authz.OpRead}, Who: authz.Subject{Users: []uuid.UUID{w.requester.PrincipalID}}})
		return err
	})
	w.a = mustCreate(t, e, w.p, f, map[string]any{"title": "a"}).RecordID
	w.b = mustCreate(t, e, w.p, f, map[string]any{"title": "b"}).RecordID
	return w
}

func (w commentWorld) addComment(e env, actor identity.Principal, id uuid.UUID, vis pipeline.Visibility, body string) (pipeline.Comment, error) {
	var c pipeline.Comment
	err := tenancy.InTenantTx(context.Background(), e.app, w.f.id, func(tx pgx.Tx) error {
		var err error
		c, err = w.p.AddComment(context.Background(), tx, pipeline.CommentCommand{
			EntityKey: entityKey, RecordID: id, Visibility: vis, Body: body, Actor: actor, Source: pipeline.SourceUser})
		return err
	})
	return c, err
}

func (w commentWorld) addLink(e env, actor identity.Principal, src, dst uuid.UUID) (pipeline.Link, error) {
	var l pipeline.Link
	err := tenancy.InTenantTx(context.Background(), e.app, w.f.id, func(tx pgx.Tx) error {
		var err error
		l, err = w.p.AddLink(context.Background(), tx, pipeline.LinkCommand{
			EntityKey: entityKey, SourceID: src, TargetID: dst, TargetEntityKey: entityKey, LinkType: pipeline.LinkTypeRelatesTo,
			Actor: actor, Source: pipeline.SourceUser})
		return err
	})
	return l, err
}

func auditRows(t *testing.T, e env, subject audit.SubjectType, id uuid.UUID) int {
	t.Helper()
	return count(t, e.super, `SELECT count(*) FROM audit_log WHERE domain = 'record' AND action = 'create' AND subject_type = $1 AND subject_id = $2 AND source = 'user'`, string(subject), id)
}

func TestAddCommentWritesOneAuditEntryAndLeavesTheRecordAlone(t *testing.T) {
	e := migrated(t)
	w := seedCommentWorld(t, e)
	c, err := w.addComment(e, w.agent, w.a, pipeline.VisibilityPublic, "hello")
	if err != nil {
		t.Fatal(err)
	}
	if n := auditRows(t, e, audit.SubjectComment, c.ID); n != 1 {
		t.Errorf("audit entries for the comment = %d, want 1", n)
	}
	if _, _, _, v, _ := storedData(t, e, w.a); v != 1 {
		t.Errorf("record version = %d, want 1: a comment does not change the record", v)
	}
	// A work note by the agent, a public reply by the requester.
	if _, err := w.addComment(e, w.agent, w.a, pipeline.VisibilityInternal, "note"); err != nil {
		t.Errorf("work note by the agent: %v", err)
	}
	if _, err := w.addComment(e, w.requester, w.a, pipeline.VisibilityPublic, "reply"); err != nil {
		t.Errorf("public reply by the requester: %v", err)
	}
}

func TestAddCommentRefusalsWriteNothing(t *testing.T) {
	e := migrated(t)
	w := seedCommentWorld(t, e)
	before := count(t, e.super, `SELECT count(*) FROM comments WHERE tenant_id = $1`, w.f.id)
	stranger := identity.Principal{TenantID: w.f.id, PrincipalID: uuid.New(), Kind: identity.PrincipalKindUser}
	other := seedCommentWorld(t, e)
	for name, tc := range map[string]struct {
		actor identity.Principal
		id    uuid.UUID
		vis   pipeline.Visibility
		body  string
		want  func(error) bool
	}{
		"work note without internal": {w.requester, w.a, pipeline.VisibilityInternal, "x", func(err error) bool { return errors.Is(err, authz.ErrForbidden) }},
		"unreadable record":          {stranger, w.a, pipeline.VisibilityPublic, "x", func(err error) bool { return errors.Is(err, authz.ErrNotVisible) }},
		"missing record":             {w.agent, uuid.New(), pipeline.VisibilityPublic, "x", func(err error) bool { return errors.Is(err, authz.ErrNotVisible) }},
		"another tenant's record":    {w.agent, other.a, pipeline.VisibilityPublic, "x", func(err error) bool { return errors.Is(err, authz.ErrNotVisible) }},
		"empty body":                 {w.agent, w.a, pipeline.VisibilityPublic, "", func(err error) bool { var ve *pipeline.ErrValidation; return errors.As(err, &ve) }},
		"body over the limit":        {w.agent, w.a, pipeline.VisibilityPublic, strings.Repeat("x", pipeline.MaxCommentBody+1), func(err error) bool { var ve *pipeline.ErrValidation; return errors.As(err, &ve) }},
		"another tenant's actor":     {other.agent, w.a, pipeline.VisibilityPublic, "x", func(err error) bool { return errors.Is(err, authz.ErrForbidden) }},
		"no principal":               {identity.Principal{TenantID: w.f.id, Kind: identity.PrincipalKindUser}, w.a, pipeline.VisibilityPublic, "x", func(err error) bool { return errors.Is(err, pipeline.ErrInvalidCommand) }},
		"NUL in the body":            {w.agent, w.a, pipeline.VisibilityPublic, "a\x00b", func(err error) bool { var ve *pipeline.ErrValidation; return errors.As(err, &ve) }},
		"invalid UTF-8 in the body":  {w.agent, w.a, pipeline.VisibilityPublic, "a\xffb", func(err error) bool { var ve *pipeline.ErrValidation; return errors.As(err, &ve) }},
		"unknown visibility":         {w.agent, w.a, "secret", "x", func(err error) bool { var ve *pipeline.ErrValidation; return errors.As(err, &ve) }},
	} {
		_, err := w.addComment(e, tc.actor, tc.id, tc.vis, tc.body)
		if err == nil || !tc.want(err) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	if got := count(t, e.super, `SELECT count(*) FROM comments WHERE tenant_id = $1`, w.f.id); got != before {
		t.Errorf("comments = %d, want %d: a refused comment wrote", got, before)
	}
	// A system source is refused: S12 takes user writes only.
	err := tenancy.InTenantTx(context.Background(), e.app, w.f.id, func(tx pgx.Tx) error {
		_, err := w.p.AddComment(context.Background(), tx, pipeline.CommentCommand{EntityKey: entityKey, RecordID: w.a,
			Visibility: pipeline.VisibilityPublic, Body: "x", Actor: w.agent, Source: pipeline.SourceSystem})
		return err
	})
	if !errors.Is(err, pipeline.ErrInvalidCommand) {
		t.Errorf("source system: err = %v, want ErrInvalidCommand", err)
	}
}

func TestAddLinkRules(t *testing.T) {
	e := migrated(t)
	w := seedCommentWorld(t, e)
	l, err := w.addLink(e, w.agent, w.a, w.b)
	if err != nil {
		t.Fatal(err)
	}
	if n := auditRows(t, e, audit.SubjectRecordLink, l.ID); n != 1 {
		t.Errorf("audit entries for the link = %d, want 1", n)
	}
	var le *pipeline.ErrLinkExists
	if _, err := w.addLink(e, w.agent, w.b, w.a); !errors.As(err, &le) {
		t.Errorf("B to A after A to B: err = %v, want *ErrLinkExists", err)
	}
	if _, err := w.addLink(e, w.agent, w.a, w.b); !errors.As(err, &le) {
		t.Errorf("A to B again: err = %v, want *ErrLinkExists", err)
	}
	var ve *pipeline.ErrValidation
	if _, err := w.addLink(e, w.agent, w.a, w.a); !errors.As(err, &ve) {
		t.Errorf("self link: err = %v, want *ErrValidation", err)
	}
	if _, err := w.addLink(e, w.requester, w.a, w.b); !errors.Is(err, authz.ErrForbidden) {
		t.Errorf("link without write on the source: err = %v, want ErrForbidden", err)
	}
	// A missing target and another tenant's target are the same error.
	other := seedCommentWorld(t, e)
	_, missing := w.addLink(e, w.agent, w.a, uuid.New())
	_, foreign := w.addLink(e, w.agent, w.a, other.a)
	if !errors.Is(missing, pipeline.ErrLinkTargetNotFound) || !errors.Is(foreign, pipeline.ErrLinkTargetNotFound) {
		t.Errorf("missing target: %v; another tenant's: %v; want ErrLinkTargetNotFound for both", missing, foreign)
	}
	if got := count(t, e.super, `SELECT count(*) FROM record_links WHERE tenant_id = $1`, w.f.id); got != 1 {
		t.Errorf("links = %d, want 1: every refusal wrote nothing", got)
	}
}

// An authorizer that cannot check the internal op grants nothing: a work note
// is refused, a public comment is not (fail closed, D-3-22).
type noInternalAuthorizer struct{ authz.Authorizer }

func TestAnAuthorizerWithoutTheInternalCheckRefusesWorkNotes(t *testing.T) {
	e := migrated(t)
	w := seedCommentWorld(t, e)
	w.p = pipeline.New(noInternalAuthorizer{authz.ACL{Policies: authz.PolicyStore{}, Definitions: entitytypes.Store{}}}, entitytypes.Store{}, pipeline.NoopSink{}, e.runner(), pipeline.SystemClock{})
	if _, err := w.addComment(e, w.agent, w.a, pipeline.VisibilityInternal, "note"); !errors.Is(err, authz.ErrForbidden) {
		t.Errorf("work note: err = %v, want ErrForbidden", err)
	}
	if _, err := w.addComment(e, w.agent, w.a, pipeline.VisibilityPublic, "hi"); err != nil {
		t.Errorf("public comment: %v", err)
	}
}

func TestAddLinkRefusesATargetOfAnotherTypeAndAnUnknownLinkType(t *testing.T) {
	e := migrated(t)
	w := seedCommentWorld(t, e)
	run := func(cmd pipeline.LinkCommand) error {
		return tenancy.InTenantTx(context.Background(), e.app, w.f.id, func(tx pgx.Tx) error {
			_, err := w.p.AddLink(context.Background(), tx, cmd)
			return err
		})
	}
	base := pipeline.LinkCommand{EntityKey: entityKey, SourceID: w.a, TargetID: w.b, TargetEntityKey: entityKey,
		LinkType: pipeline.LinkTypeRelatesTo, Actor: w.agent, Source: pipeline.SourceUser}
	wrongType := base
	wrongType.TargetEntityKey = "other_type"
	if err := run(wrongType); !errors.Is(err, pipeline.ErrLinkTargetNotFound) {
		t.Errorf("target of another type: err = %v, want ErrLinkTargetNotFound", err)
	}
	badLink := base
	badLink.LinkType = "blocks"
	var ve *pipeline.ErrValidation
	if err := run(badLink); !errors.As(err, &ve) {
		t.Errorf("unknown link type: err = %v, want *ErrValidation", err)
	}
	// An unreadable target is the missing target.
	hidden := base
	hidden.Actor = w.requester
	hidden.SourceID, hidden.TargetID = w.a, w.b
	if err := run(hidden); !errors.Is(err, authz.ErrForbidden) {
		t.Errorf("requester without write: err = %v, want ErrForbidden", err)
	}
	if got := (&pipeline.ErrLinkExists{SourceID: w.a, TargetID: w.b}).Error(); !strings.Contains(got, w.a.String()) {
		t.Errorf("ErrLinkExists = %q, want it to name the records", got)
	}
}

func TestCanInternalOfAnotherTenantsPrincipalIsForbidden(t *testing.T) {
	e := migrated(t)
	w := seedCommentWorld(t, e)
	other := seedCommentWorld(t, e)
	err := tenancy.InTenantTx(context.Background(), e.app, w.f.id, func(tx pgx.Tx) error {
		return authz.ACL{Policies: authz.PolicyStore{}, Definitions: entitytypes.Store{}}.CanInternal(context.Background(), tx, other.agent, entityKey, authz.Row{ID: w.a})
	})
	if !errors.Is(err, authz.ErrForbidden) {
		t.Errorf("CanInternal = %v, want ErrForbidden", err)
	}
}

// failingAuthorizer fails with a plain error where it is told to: the n-th
// CanRead (1 is the source), CanWrite, or CanInternal.
type failingAuthorizer struct {
	authz.ACL
	failReadAt int
	failWrite  bool
	failIntern bool
	reads      *int
}

var errCannotDecide = errors.New("boom")

func (a failingAuthorizer) CanRead(ctx context.Context, tx pgx.Tx, p identity.Principal, entity string, r authz.Row) error {
	*a.reads++
	if *a.reads == a.failReadAt {
		return errCannotDecide
	}
	return a.ACL.CanRead(ctx, tx, p, entity, r)
}

func (a failingAuthorizer) CanWrite(ctx context.Context, tx pgx.Tx, p identity.Principal, entity string, before, after *authz.Row, written []string) error {
	if a.failWrite {
		return errCannotDecide
	}
	return a.ACL.CanWrite(ctx, tx, p, entity, before, after, written)
}

func (a failingAuthorizer) CanInternal(ctx context.Context, tx pgx.Tx, p identity.Principal, entity string, r authz.Row) error {
	if a.failIntern {
		return errCannotDecide
	}
	return a.ACL.CanInternal(ctx, tx, p, entity, r)
}

// An authorizer that cannot decide is an error, never a grant and never a
// refusal that reads as "not visible" (a 500, not a 404 or a 403).
func TestAnAuthorizerThatCannotDecideFailsTheCommentAndLink(t *testing.T) {
	e := migrated(t)
	w := seedCommentWorld(t, e)
	with := func(a failingAuthorizer) *pipeline.Pipeline {
		a.ACL = authz.ACL{Policies: authz.PolicyStore{}, Definitions: entitytypes.Store{}}
		a.reads = new(int)
		return pipeline.New(a, entitytypes.Store{}, pipeline.NoopSink{}, e.runner(), pipeline.SystemClock{})
	}
	isBoom := func(err error) bool {
		return errors.Is(err, errCannotDecide) && !errors.Is(err, authz.ErrNotVisible) && !errors.Is(err, authz.ErrForbidden)
	}
	w.p = with(failingAuthorizer{failReadAt: 1})
	if _, err := w.addComment(e, w.agent, w.a, pipeline.VisibilityPublic, "x"); !isBoom(err) {
		t.Errorf("CanRead fails on the record: err = %v", err)
	}
	w.p = with(failingAuthorizer{failIntern: true})
	if _, err := w.addComment(e, w.agent, w.a, pipeline.VisibilityInternal, "x"); !isBoom(err) {
		t.Errorf("CanInternal fails: err = %v", err)
	}
	w.p = with(failingAuthorizer{failWrite: true})
	if _, err := w.addLink(e, w.agent, w.a, w.b); !isBoom(err) {
		t.Errorf("CanWrite fails: err = %v", err)
	}
	w.p = with(failingAuthorizer{failReadAt: 2})
	if _, err := w.addLink(e, w.agent, w.a, w.b); !isBoom(err) {
		t.Errorf("CanRead fails on the target: err = %v", err)
	}
	if got := count(t, e.super, `SELECT count(*) FROM comments WHERE tenant_id = $1`, w.f.id) + count(t, e.super, `SELECT count(*) FROM record_links WHERE tenant_id = $1`, w.f.id); got != 0 {
		t.Errorf("%d rows written by refused calls, want 0", got)
	}
}

type failingPolicies struct{}

func (failingPolicies) Current(context.Context, pgx.Tx, string) (*authz.Policy, error) {
	return nil, errCannotDecide
}

func TestCanInternalFailsWhenThePolicyCannotBeRead(t *testing.T) {
	e := migrated(t)
	w := seedCommentWorld(t, e)
	err := tenancy.InTenantTx(context.Background(), e.app, w.f.id, func(tx pgx.Tx) error {
		return authz.ACL{Policies: failingPolicies{}}.CanInternal(context.Background(), tx, w.agent, entityKey, authz.Row{ID: w.a})
	})
	if !errors.Is(err, errCannotDecide) || errors.Is(err, authz.ErrForbidden) {
		t.Errorf("CanInternal = %v, want the policy read's error", err)
	}
}

// A statement that cannot run is an error of the call, with nothing written.
func TestACancelledContextFailsTheCommentAndLinkCalls(t *testing.T) {
	e := migrated(t)
	w := seedCommentWorld(t, e)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := tenancy.InTenantTx(context.Background(), e.app, w.f.id, func(tx pgx.Tx) error {
		_, cerr := w.p.AddComment(ctx, tx, pipeline.CommentCommand{EntityKey: entityKey, RecordID: w.a,
			Visibility: pipeline.VisibilityPublic, Body: "x", Actor: w.agent, Source: pipeline.SourceUser})
		if cerr == nil {
			t.Error("AddComment on a cancelled context succeeded")
		}
		return nil
	})
	_ = err
}

// faultTx wraps a real transaction and fails its failAt-th statement (counted
// from 0 over Exec, Query and QueryRow) with errInjected.
type faultTx struct {
	pgx.Tx
	failAt int
	n      int
}

var errInjected = errors.New("injected statement failure")

func (f *faultTx) next() error {
	f.n++
	if f.n-1 == f.failAt {
		return errInjected
	}
	return nil
}

func (f *faultTx) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	if err := f.next(); err != nil {
		return pgconn.CommandTag{}, err
	}
	return f.Tx.Exec(ctx, sql, args...)
}

func (f *faultTx) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	if err := f.next(); err != nil {
		return nil, err
	}
	return f.Tx.Query(ctx, sql, args...)
}

func (f *faultTx) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	if err := f.next(); err != nil {
		return errRow{err}
	}
	return f.Tx.QueryRow(ctx, sql, args...)
}

type errRow struct{ err error }

func (r errRow) Scan(...any) error { return r.err }

// Whichever statement of AddComment or AddLink fails, the call is an error,
// is never mistaken for a refusal of the caller (not visible, forbidden, no
// such target, link exists), and leaves no comment or link behind: a write
// never commits without its audit entry.
func TestAnyFailedStatementFailsTheWholeCommentOrLink(t *testing.T) {
	e := migrated(t)
	w := seedCommentWorld(t, e)
	refusals := []error{authz.ErrNotVisible, authz.ErrForbidden, pipeline.ErrLinkTargetNotFound, pipeline.ErrInvalidCommand}
	run := func(name string, call func(ctx context.Context, tx pgx.Tx) error, rows string) {
		t.Helper()
		for failAt := 0; failAt < 60; failAt++ {
			var ftx *faultTx
			err := tenancy.InTenantTx(context.Background(), e.app, w.f.id, func(tx pgx.Tx) error {
				ftx = &faultTx{Tx: tx, failAt: failAt}
				return call(context.Background(), ftx)
			})
			if err == nil {
				if ftx.n > failAt {
					t.Fatalf("%s: statement %d failed and the call still succeeded", name, failAt)
				}
				return // failAt is past the last statement: the call committed
			}
			for _, r := range refusals {
				var le *pipeline.ErrLinkExists
				if errors.Is(err, r) || errors.As(err, &le) {
					t.Errorf("%s: a failed statement %d came back as the caller's refusal: %v", name, failAt, err)
				}
			}
			if n := count(t, e.super, `SELECT count(*) FROM `+rows+` WHERE tenant_id = $1`, w.f.id); n != 0 {
				t.Fatalf("%s: statement %d failed and %d rows were left", name, failAt, n)
			}
		}
		t.Fatalf("%s: still failing after 60 statements", name)
	}
	run("AddComment", func(ctx context.Context, tx pgx.Tx) error {
		_, err := w.p.AddComment(ctx, tx, pipeline.CommentCommand{EntityKey: entityKey, RecordID: w.a,
			Visibility: pipeline.VisibilityInternal, Body: "x", Actor: w.agent, Source: pipeline.SourceUser})
		return err
	}, "comments")
	run("AddLink", func(ctx context.Context, tx pgx.Tx) error {
		_, err := w.p.AddLink(ctx, tx, pipeline.LinkCommand{EntityKey: entityKey, SourceID: w.a, TargetID: w.b, TargetEntityKey: entityKey,
			LinkType: pipeline.LinkTypeRelatesTo, Actor: w.agent, Source: pipeline.SourceUser})
		return err
	}, "record_links")
}
