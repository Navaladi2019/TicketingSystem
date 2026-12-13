//go:build integration

// TICK-1405: the refusal and race paths of the transitions routes, and the
// fail-closed branches under them.

package server_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/entitytypes"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// A request, an id of another entity type, a bad body: each is the documented
// status and writes nothing.
// covers: transitionRecord 400 404 422
func TestTransitionRefusalsWriteNothing(t *testing.T) {
	e := newTransitionEnv(t)
	if rec := e.do(t, http.MethodPost, "/api/v1/entity-types", "admin-a", "tr-other-type", recTypeBody("ticket", "TKT")); rec.Code != http.StatusCreated {
		t.Fatalf("seed second type = %d: %s", rec.Code, rec.Body)
	}
	id, v := e.incidentAt(t, "user-a", "resolved")
	ver, audits := e.recordVersionAndAudit(t, id)

	for _, body := range map[string]string{
		"no to":              `{}`,
		"to empty":           `{"to": ""}`,
		"to not a string":    `{"to": 5}`,
		"to null":            `{"to": null}`,
		"comment null":       `{"to": "in_progress", "comment": null}`,
		"comment not string": `{"to": "in_progress", "comment": 7}`,
	} {
		nfProblem(t, e.transition(t, "user-a", id, etag1(v), body), http.StatusUnprocessableEntity, "record_invalid")
	}
	// A body that is not an object is refused by the contract check before
	// the handler: 400 validation_failed at /body.
	for _, body := range []string{`["in_progress"]`, `"in_progress"`} {
		rec := e.transition(t, "user-a", id, etag1(v), body)
		nfProblem(t, rec, http.StatusBadRequest, "validation_failed")
		if !strings.Contains(rec.Body.String(), `"/body"`) {
			t.Errorf("%s: pointer: %s", body, rec.Body)
		}
	}
	post := func(path string) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, path, strings.NewReader(`{"to": "in_progress"}`))
		req.Header.Set("Authorization", "Bearer user-a")
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", "tr-path-"+uuid.NewString())
		req.Header.Set("If-Match", etag1(v))
		rec := httptest.NewRecorder()
		e.h.ServeHTTP(rec, req)
		return rec
	}
	missing := post("/api/v1/records/incident/" + uuid.NewString() + "/transitions")
	for name, path := range map[string]string{
		"not a uuid":             "/api/v1/records/incident/not-a-uuid/transitions",
		"another entity type":    "/api/v1/records/ticket/" + id + "/transitions",
		"an entity type is gone": "/api/v1/records/nosuchtype/" + id + "/transitions",
	} {
		if rec := post(path); rec.Code != http.StatusNotFound || rec.Body.String() != missing.Body.String() {
			t.Errorf("%s = %d %s; want the 404 of a missing id", name, rec.Code, rec.Body)
		}
	}
	// The empty comment is reported at /comment, the route's own member.
	rec := e.transition(t, "user-a", id, etag1(v), `{"to": "in_progress", "comment": ""}`)
	nfProblem(t, rec, http.StatusUnprocessableEntity, "record_invalid")
	if !strings.Contains(rec.Body.String(), `"/comment"`) || strings.Contains(rec.Body.String(), `"/body"`) {
		t.Errorf("empty comment pointer: %s", rec.Body)
	}
	if v2, a2 := e.recordVersionAndAudit(t, id); v2 != ver || a2 != audits {
		t.Errorf("refusals wrote: version %d -> %d, audit %d -> %d", ver, v2, audits, a2)
	}
}

// GET edges: a bad id is the 404 of a missing one, and odd Accept-Language
// headers fall back to en.
// covers: listRecordTransitions 404
func TestListTransitionsEdges(t *testing.T) {
	e := newTransitionEnv(t)
	missing := e.listTransitionsRaw(t, "user-a", uuid.NewString(), "")
	bad := e.listTransitionsRaw(t, "user-a", "not-a-uuid", "")
	if bad.Code != http.StatusNotFound || bad.Body.String() != missing.Body.String() {
		t.Errorf("not a uuid = %d %s", bad.Code, bad.Body)
	}
	id, _ := e.incidentAt(t, "user-a", "resolved")
	for _, lang := range []string{"fr;q=abc", "*", "fr;q=0", "de;q=0.5, fr;q=0.5", ","} {
		got := e.listTransitions(t, "user-a", id, lang)
		if len(got) != 1 || got[0] != (transitionItem{"in_progress", "Reopen"}) {
			t.Errorf("Accept-Language %q: %v", lang, got)
		}
	}
}

// A record that moves between the version check and the row lock is the 412
// of a stale If-Match, with the new version, and the comment is rolled back.
// covers: transitionRecord 412
func TestTransitionLosingARaceIsStaleAndLeavesNoComment(t *testing.T) {
	e := newTransitionEnv(t)
	id, v := e.incidentAt(t, "user-a", "resolved")
	// The plain UPDATE below writes no audit entry.
	e.superExec(t, "ALTER TABLE records DISABLE TRIGGER records_audit_commit_check")
	t.Cleanup(func() {
		_, _ = e.super.Exec(context.Background(), "ALTER TABLE records ENABLE TRIGGER records_audit_commit_check")
	})
	watch, err := pgx.ConnectConfig(t.Context(), e.super.Config())
	if err != nil {
		t.Fatal(err)
	}
	defer watch.Close(context.Background())

	tx, err := e.super.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if _, err := tx.Exec(t.Context(), "UPDATE records SET version = version + 1 WHERE tenant_id = $1 AND id = $2", e.a.id, id); err != nil {
		t.Fatal(err)
	}
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		done <- e.transition(t, "user-a", id, etag1(v), `{"to": "in_progress", "comment": "racing"}`)
	}()
	// Wait until the POST is blocked on the row lock.
	deadline := time.Now().Add(20 * time.Second)
	for {
		var blocked bool
		if err := watch.QueryRow(t.Context(), `SELECT EXISTS (SELECT FROM pg_stat_activity WHERE wait_event_type = 'Lock' AND pid <> pg_backend_pid())`).Scan(&blocked); err != nil {
			t.Fatal(err)
		}
		if blocked {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the POST never blocked on the record's row lock")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	rec := <-done
	nfProblem(t, rec, http.StatusPreconditionFailed, "version_conflict")
	if rec.Header().Get("ETag") != etag1(v+1) {
		t.Errorf("ETag = %q, want %q", rec.Header().Get("ETag"), etag1(v+1))
	}
	var n int
	if err := e.super.QueryRow(t.Context(), "SELECT count(*) FROM comments WHERE tenant_id = $1 AND record_id = $2", e.a.id, id).Scan(&n); err != nil || n != 0 {
		t.Errorf("comments = %d, %v; want none", n, err)
	}
	if ver, _ := e.recordVersionAndAudit(t, id); ver != v+1 {
		t.Errorf("version = %d, want %d", ver, v+1)
	}
}

// The authz entry points refuse what they cannot place: a principal of
// another tenant gets no transition, and a tenant with no incident type has no
// states.
func TestTransitionChecksFailClosed(t *testing.T) {
	e := newETEnv(t)
	acl := authz.ACL{Policies: authz.PolicyStore{}, Definitions: entitytypes.Store{}}
	err := tenancy.InTenantTx(t.Context(), e.pool, e.b.id, func(tx pgx.Tx) error {
		// Tenant A's principal in tenant B's transaction.
		err := acl.CanTransition(t.Context(), tx, e.a.user, "incident", authz.Row{State: "resolved"}, "in_progress")
		if !errors.Is(err, authz.ErrForbidden) {
			return fmt.Errorf("CanTransition of another tenant's principal: %w", err)
		}
		if _, _, err := (authz.PolicyStore{}).CurrentNames(t.Context(), tx, "incident"); !errors.Is(err, authz.ErrNoEntityType) {
			return fmt.Errorf("CurrentNames with no incident type: %w", err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
