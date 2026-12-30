//go:build integration

package server_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"path"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/authz/acltest"
	"github.com/Navaladi2019/TicketingSystem/internal/entitytypes"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/outbox"
	"github.com/Navaladi2019/TicketingSystem/internal/records/pipeline"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// systemWrite makes a write without a user's permissions in tenant A.
func (e *etEnv) systemWrite(t *testing.T, cmd pipeline.Command) (res pipeline.Result, err error) {
	t.Helper()
	acl := authz.ACL{Policies: authz.PolicyStore{}, Definitions: entitytypes.Store{}}
	pipe := pipeline.New(acl, entitytypes.Store{}, pipeline.NoopSink{}, pipeline.PoolRunner{Pool: e.pool}, pipeline.SystemClock{})
	cmd.Actor = identity.Principal{TenantID: e.a.id}
	if cmd.Source == pipeline.SourceWorkflow {
		cmd.Causation = outbox.Causation{OriginID: uuid.New(), Depth: 1}
	}
	err = tenancy.InTenantTx(t.Context(), e.pool, e.a.id, func(tx pgx.Tx) error {
		res, err = pipe.Write(t.Context(), tx, cmd)
		return err
	})
	return res, err
}

// systemPatch updates a record from source with patch, a JSON object.
func (e *etEnv) systemPatch(t *testing.T, source pipeline.Source, entity, id, patch string) error {
	t.Helper()
	var version int64
	if err := e.super.QueryRow(t.Context(), `SELECT version FROM records WHERE id = $1`, id).Scan(&version); err != nil {
		t.Fatal(err)
	}
	_, err := e.systemWrite(t, pipeline.Command{
		Op: pipeline.OpUpdate, EntityKey: entity, RecordID: uuid.MustParse(id),
		ExpectedVersion: version, Data: nlData(t, patch), Source: source,
	})
	return err
}

// nlData decodes a JSON object and keeps its numbers as sent.
func nlData(t *testing.T, s string) (data map[string]any) {
	t.Helper()
	dec := json.NewDecoder(strings.NewReader(s))
	dec.UseNumber()
	if err := dec.Decode(&data); err != nil {
		t.Fatal(err)
	}
	return data
}

// nlFills are 5 characters below the limit, where a workflow's one digit fits
// beside a hidden number of 4 digits and not of 5, and the limit itself.
func nlFills() map[string]string {
	return map[string]string{"just under": strings.TrimSuffix(nlList(7), "]") + ", 1e131066]", "full": nlList(8)}
}

// wantWorkflowSaves has a workflow set amount in the record, and checks that
// reader sees it and doesn't see the field hidden.
func (e *etEnv) wantWorkflowSaves(t *testing.T, entity, id, reader, hidden string) {
	t.Helper()
	if err := e.systemPatch(t, pipeline.SourceWorkflow, entity, id, `{"amount": 5}`); err != nil {
		t.Errorf("the workflow's write = %v, want it saved", err)
	}
	rec := e.do(t, http.MethodGet, "/api/v1/records/"+entity+"/"+id, reader, "", "")
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), hidden) {
		t.Fatalf("GET = %d; %s must be hidden from the caller, or the test proves nothing", rec.Code, hidden)
	}
	if !strings.Contains(rec.Body.String(), `"amount":5`) {
		t.Error("the caller doesn't see the workflow's number")
	}
}

// A user who may not read salary fills a field they may write up to a chosen
// length. Whether a workflow's later number is saved, which they can read, must
// not depend on how long the salary is.
func TestNumberLimitOfWorkflowWritesHidesHiddenNumbers(t *testing.T) {
	c := newNLEnv(t)
	c.hide(t, "salary")
	for name, fill := range nlFills() {
		for _, salary := range []string{"1234", "12345"} {
			t.Run(fmt.Sprintf("%s, %d digits", name, len(salary)), func(t *testing.T) {
				id := c.stored(t, "lookalike-a", `{"short_description": "x", "salary": `+salary+`}`)
				c.mustPatch(t, "user-a", id, `{"any": `+fill+`}`)
				c.wantWorkflowSaves(t, "incident", id, "user-a", "salary")
			})
		}
	}
}

// The same for an outside user and a field without a mask, which is hidden
// from them only because it isn't on their read list. They fill the record as
// they create it: they can't edit one.
func TestNumberLimitOfWorkflowWritesHidesUnlistedNumbers(t *testing.T) {
	e := newRecEnv(t)
	x := e.addOutsideToken(t)
	body := strings.Replace(portalTypeBody(), `"description": {"type": "string"}`, `"any": {}, "amount": {"type": "number"}, "salary": {}`, 1)
	if rec := e.do(t, http.MethodPost, "/api/v1/entity-types", "admin-a", "t-portal", body); rec.Code != http.StatusCreated {
		t.Fatalf("portal type = %d %s", rec.Code, rec.Body)
	}
	e.publishACL(t, e.a.id, "portal", acltest.AllowUsers(e.a.admin.PrincipalID, e.a.user.PrincipalID),
		authz.Rule{ID: "outside", Ops: []string{authz.OpRead, authz.OpWrite}, Who: authz.Subject{Users: []uuid.UUID{x}}})
	e.setExternalAccess(t, `{"enabled": true, "types": {"portal": {"read": ["short_description", "state", "requester", "any", "amount"], "write": ["short_description", "any"]}}}`)
	for name, fill := range nlFills() {
		for _, salary := range []string{"1234", "12345"} {
			t.Run(fmt.Sprintf("%s, %d digits", name, len(salary)), func(t *testing.T) {
				rec := e.createRec(t, "outside-a", "portal", "own-"+uuid.NewString(), `{"short_description": "mine", "any": `+fill+`}`)
				if rec.Code != http.StatusCreated {
					t.Fatalf("create = %d: %.300s", rec.Code, rec.Body)
				}
				id := path.Base(rec.Header().Get("Location"))
				(&ccEnv{etEnv: e}).edit(t, id, `data = data || '{"salary": `+salary+`}'`)
				e.wantWorkflowSaves(t, "portal", id, "outside-a", "salary")
			})
		}
	}
}

// A write without a user's permissions may send 1 MiB of numbers itself, and
// what is stored never makes room for more.
func TestNumbersSentBySystemWritesAreLimited(t *testing.T) {
	c := newNLEnv(t)
	id := c.stored(t, "user-a", `{"short_description": "x"}`)
	c.edit(t, id, `data = data || '{"any": {"a": `+nlList(9)+`}}'`)
	before, rows := c.row(t, id), rowCounts(t, c.etEnv)
	for _, source := range []pipeline.Source{pipeline.SourceRule, pipeline.SourceWorkflow, pipeline.SourceFunction, pipeline.SourceSystem} {
		for name, tc := range map[string]struct{ patch, field string }{
			"the same values again": {`{"any": {"a": ` + nlList(9) + `}}`, "/any"},
			// The stored part of any is longer than salary, and doesn't count.
			"two fields": {`{"any": {"b": ` + nlList(4) + `}, "salary": ` + nlList(5) + `}`, "/salary"},
		} {
			err := c.systemPatch(t, source, "incident", id, tc.patch)
			if err == nil || !strings.Contains(err.Error(), tc.field+" ("+nlRule+")") {
				t.Errorf("%s, %s = %v, want %s %s", source, name, err, tc.field, nlRule)
			}
		}
		_, err := c.systemWrite(t, pipeline.Command{
			Op: pipeline.OpCreate, EntityKey: "incident", Source: source,
			Data: nlData(t, `{"short_description": "x", "any": `+nlList(9)+`}`),
		})
		if err == nil || !strings.Contains(err.Error(), "/any ("+nlRule+")") {
			t.Errorf("%s, create = %v, want /any %s", source, err, nlRule)
		}
	}
	if after := c.row(t, id); after != before {
		t.Error("a refused write changed the row")
	}
	if after := rowCounts(t, c.etEnv); after != rows {
		t.Errorf("rows %s after the refusals, want %s", after, rows)
	}
	if err := c.systemPatch(t, pipeline.SourceWorkflow, "incident", id, `{"salary": `+nlList(8)+`}`); err != nil {
		t.Errorf("8 numbers on a record over the limit = %v, want them saved", err)
	}
}

// A workflow's change of category is saved whatever it sets aside or brings
// back: the same moves are refused to a user in TestNumbersSetAsideAreLimited.
func TestNumbersSetAsideByAWorkflowAreNotLimited(t *testing.T) {
	c := newNLEnv(t)
	id := c.stored(t, "user-a", `{"short_description": "x", "category": "hardware", "h": `+nlList(5)+`}`)
	c.mustPatch(t, "user-a", id, `{"category": "software", "s": `+nlList(5)+`}`)
	if err := c.systemPatch(t, pipeline.SourceWorkflow, "incident", id, `{"category": "network"}`); err != nil {
		t.Errorf("setting aside 10 = %v, want it saved", err)
	}
	c.mustPatch(t, "user-a", id, `{"any": `+nlList(5)+`}`)
	if err := c.systemPatch(t, pipeline.SourceWorkflow, "incident", id, `{"category": "hardware"}`); err != nil {
		t.Errorf("bringing 5 back beside 5 = %v, want it saved", err)
	}
	if r := c.row(t, id); !strings.Contains(r.Data, `"h"`) || !strings.Contains(r.Dormant, `"s"`) || strings.Contains(r.Dormant, `"h"`) {
		t.Error("the values didn't move with the category")
	}
}
