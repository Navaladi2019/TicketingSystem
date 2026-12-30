//go:build integration

package server_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/entitytypes"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/outbox"
	"github.com/Navaladi2019/TicketingSystem/internal/records/pipeline"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// A user who may not read salary fills a field they may write up to a chosen
// length. Whether a workflow's later number is saved, which they can read, must
// not depend on how long the salary is.
func TestNumberLimitOfWorkflowWritesHidesHiddenNumbers(t *testing.T) {
	c := newNLEnv(t)
	c.hide(t, "salary")
	acl := authz.ACL{Policies: authz.PolicyStore{}, Definitions: entitytypes.Store{}}
	pipe := pipeline.New(acl, entitytypes.Store{}, pipeline.NoopSink{}, pipeline.PoolRunner{Pool: c.pool}, pipeline.SystemClock{})
	// 1,048,576 minus 5 characters: with the workflow's one digit, a salary of
	// up to 4 digits fits and one of 5 does not.
	fill := strings.TrimSuffix(nlList(7), "]") + ", 1e131066]"
	seen := map[string]string{}
	for _, salary := range []string{"1234", "12345"} {
		id := c.stored(t, "lookalike-a", `{"short_description": "x", "salary": `+salary+`}`)
		c.mustPatch(t, "user-a", id, `{"any": `+fill+`}`)
		err := tenancy.InTenantTx(t.Context(), c.pool, c.a.id, func(tx pgx.Tx) error {
			_, err := pipe.Write(t.Context(), tx, pipeline.Command{
				Op: pipeline.OpUpdate, EntityKey: "incident", RecordID: uuid.MustParse(id), ExpectedVersion: 2,
				Data: map[string]any{"amount": 5}, Source: pipeline.SourceWorkflow, Actor: identity.Principal{TenantID: c.a.id},
				Causation: outbox.Causation{OriginID: uuid.New(), Depth: 1},
			})
			return err
		})
		t.Logf("salary of %d digits: workflow write = %v", len(salary), err)
		rec := c.do(t, http.MethodGet, "/api/v1/records/incident/"+id, "user-a", "", "")
		if strings.Contains(rec.Body.String(), "salary") {
			t.Fatal("the caller reads salary; the test proves nothing")
		}
		seen[salary] = "amount absent"
		if strings.Contains(rec.Body.String(), `"amount":5`) {
			seen[salary] = "amount saved"
		}
	}
	if seen["1234"] != seen["12345"] {
		t.Errorf("a user who may not read salary can tell its length: %v", seen)
	}
}
