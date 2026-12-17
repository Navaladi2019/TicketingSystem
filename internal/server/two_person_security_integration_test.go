//go:build integration

// Security review of PR #1307 (TICK-1420, ADR-012-A1 A1-8): one person must
// not pass the two-person rule with a second principal that only looks
// separate because a fact about it is missing.

package server_test

import (
	"errors"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/authz"
)

// An integration principal in the admins group files the request, and the
// person who holds its client secret approves it. Group sync records a service
// account with no email and federated_links '[]' (internal/groupsync), so
// neither separation check can match. The request may be refused when it is
// filed or when it is approved; it must not publish.
func TestIntegrationRequesterIsNotASecondPerson(t *testing.T) {
	for _, kind := range []authz.ChangeRequestKind{authz.ChangeRequestACL, authz.ChangeRequestSetting} {
		t.Run(string(kind), func(t *testing.T) {
			e := newTPEnv(t)
			bot := e.addAdmin(t, e.a, "bot")
			e.sql(t, "UPDATE principals SET kind = 'integration', email = NULL WHERE id = $1", bot)
			in := authz.ChangeRequestInput{Kind: kind, By: as(bot)}
			if kind == authz.ChangeRequestACL {
				in = e.aclInput(e.wider(t), 1)
				in.By = as(bot)
			}
			versions, _ := e.aclCounts(t)
			if r, err := e.file(t, in); err == nil {
				if _, err := e.approve(t, e.a.id, r.ID, as(e.bob)); err == nil {
					t.Error("a person approved the request of an integration they may control, want a refusal")
				}
			}
			if v, _ := e.aclCounts(t); v != versions {
				t.Errorf("%d acl versions written, want none", v-versions)
			}
			if n := e.count(t, "SELECT count(*) FROM tenants WHERE id = $1 AND access_two_person", e.a.id); n != 1 {
				t.Error("the two-person rule was turned off")
			}
		})
	}
}

// A missing or blank email cannot show that two accounts are two people, so it
// refuses like NULL federated_links and NULL added_at do.
func TestMissingEmailIsNotSeparate(t *testing.T) {
	for _, c := range []struct {
		name                string
		requester, approver any
	}{
		{"both missing", nil, nil},
		{"the approver's missing", "alice@example.test", nil},
		{"the requester's missing", nil, "carol@example.test"},
		{"both blank", "", " "},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newTPEnv(t)
			alice, approver := e.a.admin.PrincipalID, e.bob
			e.sql(t, "UPDATE principals SET email = $2, federated_links = '[]' WHERE id = $1", alice, c.requester)
			e.sql(t, "UPDATE principals SET email = $2 WHERE id = $1", approver, c.approver)
			versions, _ := e.aclCounts(t)
			r := e.mustFile(t, e.aclInput(e.wider(t), 1))
			if _, err := e.approve(t, e.a.id, r.ID, as(approver)); !errors.Is(err, authz.ErrApproverNotSeparate) {
				t.Errorf("approve = %v, want ErrApproverNotSeparate", err)
			}
			if v, _ := e.aclCounts(t); v != versions {
				t.Errorf("%d acl versions written, want none", v-versions)
			}
		})
	}
}
