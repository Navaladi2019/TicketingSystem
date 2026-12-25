//go:build integration

// TICK-1422: the mask-coupling check of access change requests. A masked
// field must not show up in record numbers, at filing and at approval.

package server_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/identity"
)

const visaFilePath = "/api/v1/entity-types/visa/access-change-requests"

// crMaskEnv is newMaskFmtEnv with a readable type, the two-person rule on and
// a second admin.
type crMaskEnv struct {
	*maskFmtEnv
	api apiEnv
}

func newCRMaskEnv(t *testing.T) crMaskEnv {
	t.Helper()
	e := newMaskFmtEnv(t)
	tp := apiEnv{&tpEnv{etEnv: e.etEnv}}
	tp.setTwoPerson(t, e.a.id, false)
	if rec := e.put(t, "admin-a", `{"rules": [`+e.readRule()+`], "masks": []}`); rec.Code != http.StatusOK {
		t.Fatalf("baseline policy = %d: %s", rec.Code, rec.Body)
	}
	tp.setTwoPerson(t, e.a.id, true)
	tp.bob = tp.addAdmin(t, e.a, "bob")
	e.tokens["bob-a"] = identity.Principal{TenantID: e.a.id, PrincipalID: tp.bob, Kind: identity.PrincipalKindUser, Groups: []uuid.UUID{e.a.adminGroup}}
	return crMaskEnv{e, tp}
}

// file files a widening request that also masks the field branch.
func (e crMaskEnv) file(t *testing.T) *httptest.ResponseRecorder {
	t.Helper()
	version, err := strconv.Atoi(strings.Trim(strings.TrimPrefix(e.etag(t), "W/"), `"`))
	if err != nil {
		t.Fatal(err)
	}
	wider := `{"id": "r2", "ops": ["read"], "who": {"users": [` + uuidList(e.a.user.PrincipalID) + `]}}`
	body := fmt.Sprintf(`{"document": [%s, %s], "masks": [%s], "base_acl_version": %d}`, e.readRule(), wider, e.mask("branch"), version)
	return e.do(t, http.MethodPost, visaFilePath, "admin-a", uuid.NewString(), body)
}

// covers: createAccessChangeRequest 422
func TestTick1422FilingAMaskOnAFormatFieldIsRefused(t *testing.T) {
	e := newCRMaskEnv(t)
	before, written := e.state(t), e.api.written(t)
	e.wantConflict(t, e.file(t), before)
	if after := e.api.written(t); after != written {
		t.Errorf("a refused filing wrote: %s, then %s", written, after)
	}
}

// The format may start to use the field after the request was filed: a
// definition publish compares it with the published masks only.
//
// covers: approveAccessChangeRequest 422
func TestTick1422ApprovingAMaskOnAFormatFieldIsRefused(t *testing.T) {
	e := newCRMaskEnv(t)
	publish := func(numberFormat string) {
		t.Helper()
		body := fmt.Sprintf(`{"definition": {"schema": %s, %s}, "number_format": %s}`,
			branchETSchema(true, true, branchEnum), etDefTail, numberFormat)
		if rec := e.publish(t, "admin-a", "visa", "", body); rec.Code != http.StatusCreated {
			t.Fatalf("publish = %d: %s", rec.Code, rec.Body)
		}
	}
	publish("null")
	r := decodeInto[crBody](t, e.file(t), http.StatusCreated)
	publish(ref(e.createFormat(t, "admin-a", "by_branch_again", branchFormat), 1))

	before, written := e.state(t), e.api.written(t)
	e.wantConflict(t, e.api.decide(t, r.ID, "approve", "bob-a"), before)
	if after := e.api.written(t); after != written {
		t.Errorf("a refused approval wrote: %s, then %s", written, after)
	}
	if s := e.api.state(t, r.ID); s != "pending" {
		t.Errorf("state = %s", s)
	}
}
