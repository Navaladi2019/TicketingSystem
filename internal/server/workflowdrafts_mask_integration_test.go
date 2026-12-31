//go:build integration

// Security review of TICK-1883: draft:check and draft:publish give the
// already-due count too, so a date masked from the admin who asks must not be
// counted there either (P3-34, authz.CheckQueryFields; ADR-012-A1 A1-10).

package server_test

import (
	"encoding/json"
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

// An admin the mask hides "due" from could otherwise move the offset of a
// draft and check it until the count says the date.
// covers: checkWorkflowDefinitionDraft 200
// covers: publishWorkflowDefinitionDraft 201
func TestWorkflowDraftDoesNotRevealAMaskedDate(t *testing.T) {
	e := newDateEnv(t)
	today, err := time.Parse(time.DateOnly, e.today(t))
	if err != nil {
		t.Fatal(err)
	}
	e.createDated(t, "user-a", today.AddDate(0, 0, 137).Format(time.DateOnly))
	body := func(days int) string { return draftOf(dueBody("due", fmt.Sprintf("-P%dD", days), ""), 0) }
	etag := e.mustDraft(t, "admin-a", "w_probe", body(3650))

	// The control: without a mask the check counts the record.
	const counted = `"count":1`
	if c := e.mustCheck(t, "w_probe"); !strings.Contains(string(c.DateTrigger), counted) {
		t.Fatalf("without a mask date_trigger = %s, want %s", c.DateTrigger, counted)
	}

	only := authz.Subject{Users: []uuid.UUID{e.a.user.PrincipalID}}
	if err := tenancy.InTenantTx(t.Context(), e.pool, e.a.id, func(tx pgx.Tx) error {
		_, err := acltest.PublishPolicy(t.Context(), tx, "incident",
			[]authz.Rule{acltest.AllowUsers(e.a.admin.PrincipalID, e.a.user.PrincipalID)},
			[]authz.Mask{{Field: "due", Read: only, Write: only}})
		return err
	}); err != nil {
		t.Fatal(err)
	}

	uncounted := func(what string, raw json.RawMessage) {
		t.Helper()
		var d map[string]any
		if err := json.Unmarshal(raw, &d); err != nil {
			t.Fatalf("%s: %v: %s", what, err, raw)
		}
		if v, ok := d["already_due"]; !ok || v != nil {
			t.Errorf("%s counts on a field masked from the admin: %s", what, raw)
		}
	}
	for _, days := range []int{3650, 137, 136} {
		rec := e.saveDraft(t, "admin-a", "w_probe", etag, body(days))
		if rec.Code != http.StatusOK {
			t.Fatalf("save = %d: %s", rec.Code, rec.Body)
		}
		etag = rec.Header().Get("ETag")
		uncounted(fmt.Sprintf("a check at -P%dD", days), e.mustCheck(t, "w_probe").DateTrigger)
	}
	out := decodeInto[struct {
		DateTrigger json.RawMessage `json:"date_trigger"`
	}](t, e.publishDraft(t, "admin-a", "w_probe", "", etag, `{}`), http.StatusCreated)
	uncounted("a publish of the draft", out.DateTrigger)
}
