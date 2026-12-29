//go:build ignore

package main

// What is timed: the callers, the tenant's rules and the list queries of
// RFC-059 section 7. No database here, so golden_test.go writes the same SQL.

import (
	"crypto/md5"
	"fmt"
	"net/url"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/externalaccess"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
	"github.com/Navaladi2019/TicketingSystem/internal/records/pipeline"
	"github.com/Navaladi2019/TicketingSystem/internal/server"
)

const (
	entityKey = "ticket"
	pageLimit = 50
)

// id is the seed's spike_id: md5(s)::uuid.
func id(s string) uuid.UUID { return md5.Sum([]byte(s)) }

func companyID(c int) uuid.UUID { return id(fmt.Sprintf("company%d", c)) }
func personID(c, k int) uuid.UUID {
	return id(fmt.Sprintf("person%d/%d", c, k))
}

// The companies the lists use, by the size they have at full scale.
var companies = []struct {
	C    int
	Size string
}{{1, "200000"}, {2, "10000"}, {22, "100"}}

const ticketSchema = `{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "type": "object",
  "additionalProperties": false,
  "required": ["short_description", "state"],
  "properties": {
    "short_description": {"type": "string", "minLength": 1, "maxLength": 160},
    "description": {"type": "string", "maxLength": 4000},
    "priority": {"type": "string", "enum": ["1", "2", "3", "4", "5"]},
    "category": {"type": "string", "maxLength": 40},
    "impact": {"type": "integer"},
    "tags": {"type": "array", "items": {"type": "string"}},
    "site": {"type": "string", "maxLength": 10},
    "state": {"type": "string", "enum": ["new", "in_progress", "on_hold", "escalated", "closed"], "default": "new"},
    "group": {"type": "string", "format": "uuid"},
    "assignee": {"type": "string", "format": "uuid"},
    "requester": {"type": "string", "format": "uuid"}
  }
}`

func ticketDefinition() metadata.Definition {
	return metadata.Definition{
		Key: entityKey, Schema: []byte(ticketSchema), NumberPrefix: "TKT",
		FixedColumns: map[string]string{"state": metadata.ColumnState, "group": metadata.ColumnAssignmentGroupID,
			"assignee": metadata.ColumnAssigneeID, "requester": metadata.ColumnRequesterID},
		States: metadata.StateModel{Initial: "new", States: []string{"new", "in_progress", "on_hold", "escalated", "closed"},
			Transitions: []metadata.Transition{{From: "new", To: "in_progress"}, {From: "in_progress", To: "on_hold"},
				{From: "on_hold", To: "in_progress"}, {From: "in_progress", To: "escalated"}, {From: "in_progress", To: "closed"}, {From: "new", To: "closed"}}},
	}
}

// The tenant's rules. Case 1, 2, 5: "the requester may read", which RFC-059
// section 2 calls most tenants' rule. Case 3: a rare state, a rare group.
const isRequester = `{"cmp":{"column":"requester_id","op":"eq","caller":"self"}}`

func readRule(when string) string {
	return `{"format":2,"conditions":[],"policies":[{"name":"customers","ops":["read"],"when":` + when + `}]}`
}

var (
	ruleRequester = readRule(isRequester)
	ruleRareState = readRule(`{"cmp":{"column":"state","op":"in","values":["escalated"]}}`)
	ruleRareGroup = readRule(fmt.Sprintf(`{"cmp":{"column":"assignment_group_id","op":"in","values":[%q]}}`, id("group0/0")))
)

// Case 4 writes: the requester reads, writes and moves their own tickets.
var ruleWrite = `{"format":2,"conditions":[],"policies":[{"name":"customers","ops":["read","write"],"when":` + isRequester + `},` +
	`{"name":"moves","ops":["transition"],"to":["in_progress","closed"],"when":` + isRequester + `}]}`

// listCell is one list request.
type listCell struct {
	Name    string
	Case    int
	Company int
	Size    string
	Rule    string
	Filter  url.Values
	Sort    string
	Pages   []int // the pages timed; the last one that exists stands for a missing one
	// LimitMS judges page and count p95; PageJudged is false for RR26.
	LimitMS    float64
	PageJudged bool
}

func listCells() []listCell {
	var out []listCell
	for _, c := range companies {
		out = append(out, listCell{Name: "case1-" + c.Size, Case: 1, Company: c.C, Size: c.Size, Rule: ruleRequester, Sort: "-updated_at",
			Pages: []int{1, 20}, LimitMS: 50, PageJudged: true})
	}
	for _, s := range []struct{ name, sort string }{{"state-desc", "-state"}, {"state-asc", "state"}, {"updated-desc", "-updated_at"}, {"updated-asc", "updated_at"}} {
		out = append(out, listCell{Name: "case2-sort-" + s.name, Case: 2, Company: 1, Size: "200000", Rule: ruleRequester, Sort: s.sort, Pages: []int{1}, LimitMS: 50, PageJudged: true})
	}
	for _, f := range []struct{ name, state string }{{"50pct", "closed"}, {"1.6pct", "on_hold"}, {"0.1pct", "escalated"}} {
		out = append(out, listCell{Name: "case2-state-" + f.name, Case: 2, Company: 1, Size: "200000", Rule: ruleRequester, Sort: "-updated_at",
			Filter: url.Values{"filter[state]": {f.state}}, Pages: []int{1}, LimitMS: 50, PageJudged: true})
	}
	out = append(out,
		listCell{Name: "case3-rule-state", Case: 3, Company: 1, Size: "200000", Rule: ruleRareState, Sort: "-updated_at", Pages: []int{1}, LimitMS: 150, PageJudged: true},
		listCell{Name: "case3-rule-group", Case: 3, Company: 1, Size: "200000", Rule: ruleRareGroup, Sort: "-updated_at", Pages: []int{1}, LimitMS: 170, PageJudged: false})
	return out
}

// member is person 0 of company c, with the right to see the ticket type.
func member(tenant, def uuid.UUID, c int) identity.Principal {
	return identity.Principal{TenantID: tenant, PrincipalID: personID(c, 0), Kind: identity.PrincipalKindExternal,
		ExternalMethod: externalaccess.MethodEmail, SpikeCompany: companyID(c), SpikeSee: []uuid.UUID{def}}
}

func policy(def uuid.UUID, doc string) (*authz.Policy, error) {
	d, err := authz.Decode([]byte(doc))
	if err != nil {
		return nil, fmt.Errorf("rule %s: %w", doc, err)
	}
	return &authz.Policy{EntityDefinitionID: def, EntityType: entityKey, Version: 1, Document: d}, nil
}

// query is the route's list query of c, after a position (nil for page 1).
func (c listCell) query(compiled *metadata.Compiled, tenant, def uuid.UUID, after []byte) (pipeline.ListQuery, error) {
	return c.queryFor(compiled, tenant, def, after, true)
}

// queryFor is query for the member, or for the same person with no company.
func (c listCell) queryFor(compiled *metadata.Compiled, tenant, def uuid.UUID, after []byte, inCompany bool) (pipeline.ListQuery, error) {
	pol, err := policy(def, c.Rule)
	if err != nil {
		return pipeline.ListQuery{}, err
	}
	p := member(tenant, def, c.Company)
	if !inCompany {
		p.SpikeCompany, p.SpikeSee = uuid.Nil, nil
	}
	return server.SpikeListQuery(compiled, pol, p, def, c.Filter, c.Sort, pageLimit, after)
}
