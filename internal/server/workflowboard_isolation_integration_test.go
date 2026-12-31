//go:build integration

package server_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/authz/acltest"
)

// ADR-024-E4 ("The counting limit"): to a reader with a hidden choice, "hidden"
// isn't fully counted as soon as any step is over the limit. That has to hold
// if only an older version has the choice, and whether or not a run of that
// version was among those read: "null" would tell that the retried run, which
// the list of "hidden" shows, is at the full step.
// covers: getWorkflowBoard 200
func TestWorkflowBoardLimitKeepsRetriedRunsHidden(t *testing.T) {
	e := newRunEnv(t)
	v1 := e.publish(t, "admin-a", "decides", decideSteps)
	v2 := e.publish(t, "admin-a", "decides", openSteps)
	e.many(t, 1001, runRow{version: v2, step: "a"})
	e.policy(t, "note")
	retry := e.run(t, runRow{version: v1, step: "a", retry: true, start: "a"})
	// The newest run, so it is past the limit.
	last := uuid.MustParse("ffffffff-ffff-7fff-bfff-ffffffffffff")
	if _, err := e.super.Exec(t.Context(), "UPDATE workflow_ref SET outbox_id = $2 WHERE outbox_id = $1", retry, last); err != nil {
		t.Fatal(err)
	}
	if got := cardIDs(e.cards(t, "admin-a", "decides", "runs=hidden", 5)); len(got) != 1 || got[0] != last {
		t.Fatalf("control: hidden lists %v, want the retried run", got)
	}
	e.wantBoard(t, "a retried run past the limit", "admin-a", "decides", "", "failed 0 | a many, b 0, z 0 | hidden many")
	// With a version, only that version counts, and this one hides nothing.
	e.wantBoard(t, "a version without the choice", "admin-a", "decides", "?version=2", "failed 0 | a many, b 0, z 0 | hidden null")
}

// Nor may "hidden" depend on runs that the reader can't see.
// covers: getWorkflowBoard 200
func TestWorkflowBoardLimitTellsNothingOfUnseenRuns(t *testing.T) {
	e := newRunEnv(t)
	v1 := e.publish(t, "admin-a", "decides", decideSteps)
	v2 := e.publish(t, "admin-a", "decides", openSteps)
	e.many(t, 1001, runRow{version: v2, step: "a"})
	e.rules(t, []string{"note"}, []authz.Rule{own(), acltest.AllowUsers(e.a.admin.PrincipalID)}...)
	before := e.boardOf(t, "auditor-a", "decides", "").String()
	e.run(t, runRow{version: v1, step: "late"})
	if after := e.boardOf(t, "auditor-a", "decides", "").String(); after != before {
		t.Errorf("a run on a record that the auditor can't read changed the board:\n%s\nbefore\n%s", after, before)
	}
}
