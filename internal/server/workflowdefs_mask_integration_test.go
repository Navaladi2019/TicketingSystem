//go:build integration

// Security review of S78 (TICK-1567): the already-due count of a workflow
// publish is a count on a field, so a date masked from the admin who asks must
// not be counted for them (P3-34, authz.CheckQueryFields; ADR-012-A1 A1-10).

package server_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/authz/acltest"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// An admin the mask hides "due" from cannot read it or filter on it. Moving
// the offset of a trial run must not tell them the date either.
// covers: publishWorkflowDefinitionVersion 200 400
func TestWorkflowTrialDoesNotRevealAMaskedDate(t *testing.T) {
	e := newDateEnv(t)
	today, err := time.Parse(time.DateOnly, e.today(t))
	if err != nil {
		t.Fatal(err)
	}
	const secretDays = 137
	secret := today.AddDate(0, 0, secretDays).Format(time.DateOnly)
	only := authz.Subject{Users: []uuid.UUID{e.a.user.PrincipalID}}
	if err := tenancy.InTenantTx(t.Context(), e.pool, e.a.id, func(tx pgx.Tx) error {
		_, err := acltest.PublishPolicy(t.Context(), tx, "incident",
			[]authz.Rule{acltest.AllowUsers(e.a.admin.PrincipalID, e.a.user.PrincipalID)},
			[]authz.Mask{{Field: "due", Read: only, Write: only}})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	e.createDated(t, "user-a", secret)

	// The control: the list refuses a filter on the field for this admin.
	rec, _ := e.list(t, "admin-a", "incident", "filter[due]="+secret)
	listCode(t, rec, http.StatusBadRequest, "masked_field")

	// due reports whether a trial "n days before due" counts the record.
	answered := false
	due := func(n int) bool {
		code, b := e.wfPublishQ(t, "admin-a", "w_probe", "w-m-"+uuid.NewString(), "?dry_run=true", dueBody("due", fmt.Sprintf("-P%dD", n), ""))
		if code == http.StatusBadRequest && strings.Contains(string(b), "masked_field") {
			return false
		}
		if code != http.StatusOK {
			t.Fatalf("trial run at -P%dD = %d: %s", n, code, b)
		}
		a := parseDate(t, b)
		if a.DateTrigger == nil || a.DateTrigger.AlreadyDue == nil {
			return false
		}
		answered = true
		return a.DateTrigger.AlreadyDue.Count > 0
	}
	lo, hi, calls := 0, 3650, 0 // 3650 is the widest offset; the smallest offset that counts it is the date
	for lo < hi {
		mid := (lo + hi) / 2
		calls++
		if due(mid) {
			hi = mid
		} else {
			lo = mid + 1
		}
	}
	if answered {
		t.Errorf("trial runs count on a field masked from the admin: %d calls give due = %s (stored %s)",
			calls, today.AddDate(0, 0, lo).Format(time.DateOnly), secret)
	}
	// A real publish gives the same count.
	code, b := e.wfPublishQ(t, "admin-a", "w_probe", "w-m-real", "", dueBody("due", "-P3650D", ""))
	switch {
	case code == http.StatusBadRequest && strings.Contains(string(b), "masked_field"):
	case code != http.StatusCreated:
		t.Fatalf("publish = %d: %s", code, b)
	default:
		if a := parseDate(t, b); a.DateTrigger != nil && a.DateTrigger.AlreadyDue != nil {
			t.Errorf("a publish counts on a field masked from the admin: %+v", *a.DateTrigger.AlreadyDue)
		}
	}
}
