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
// neither separation check can match. The request is refused when it is filed
// (ADR-012-E1).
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
			if _, err := e.file(t, in); !errors.Is(err, authz.ErrRequesterNotUser) {
				t.Errorf("file = %v, want ErrRequesterNotUser", err)
			}
			if n := e.count(t, "SELECT count(*) FROM access_change_request"); n != 0 {
				t.Errorf("%d requests stored, want none", n)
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

// A stored request whose requester is an integration is refused at approval as
// well. The requester has an email and the approver another, so only the check
// on the requester's kind can refuse it.
func TestStoredRequestOfAnIntegrationIsNotApproved(t *testing.T) {
	for _, kind := range []authz.ChangeRequestKind{authz.ChangeRequestACL, authz.ChangeRequestSetting} {
		t.Run(string(kind), func(t *testing.T) {
			e := newTPEnv(t)
			bot := e.addAdmin(t, e.a, "bot")
			in := authz.ChangeRequestInput{Kind: kind, By: as(bot)}
			if kind == authz.ChangeRequestACL {
				in = e.aclInput(e.wider(t), 1)
				in.By = as(bot)
			}
			r := e.mustFile(t, in)
			e.sql(t, "UPDATE principals SET kind = 'integration' WHERE id = $1", bot)
			versions, _ := e.aclCounts(t)
			if _, err := e.approve(t, e.a.id, r.ID, as(e.bob)); !errors.Is(err, authz.ErrApproverNotSeparate) {
				t.Errorf("approve = %v, want ErrApproverNotSeparate", err)
			}
			if v, _ := e.aclCounts(t); v != versions {
				t.Errorf("%d acl versions written, want none", v-versions)
			}
			if n := e.count(t, "SELECT count(*) FROM tenants WHERE id = $1 AND access_two_person", e.a.id); n != 1 {
				t.Error("the two-person rule was turned off")
			}
			if got := e.state(t, r.ID); got != "pending" {
				t.Errorf("state = %s, want pending", got)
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

// Emails are read at approval: a request that was refused because the
// approver's address was missing is approved once it is set (ADR-012-E1 E1-3).
func TestWaitingRequestIsApprovedOnceTheEmailIsSet(t *testing.T) {
	e := newTPEnv(t)
	e.sql(t, "UPDATE principals SET email = NULL WHERE id = $1", e.bob)
	versions, _ := e.aclCounts(t)
	r := e.mustFile(t, e.aclInput(e.wider(t), 1))
	if _, err := e.approve(t, e.a.id, r.ID, as(e.bob)); !errors.Is(err, authz.ErrApproverNotSeparate) {
		t.Errorf("approve with no address = %v, want ErrApproverNotSeparate", err)
	}
	e.sql(t, "UPDATE principals SET email = 'bob@second.test' WHERE id = $1", e.bob)
	if pub, err := e.approve(t, e.a.id, r.ID, as(e.bob)); err != nil || pub.Version != 2 {
		t.Errorf("approve with the address set = %+v, %v, want version 2", pub, err)
	}
	if v, _ := e.aclCounts(t); v != versions+1 {
		t.Errorf("%d acl versions written, want 1", v-versions)
	}
}
