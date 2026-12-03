//go:build integration

// TICK-680 (PLAN-006 P6-14; ADR-005 §3.1 {field:<key>}, §3.3, §3.4, §4.1,
// §4.3): a type linked to a format with field tokens takes each create's
// number from the counter of its record's mapped code, on both numbering
// paths; the publish refuses a property that breaks a §3.4 rule, so an
// unmapped enum value never reaches a create; and the disjointness check
// reads a stored epoch's next-token set (N1). Against a real PostgreSQL.

package pipeline_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/authz/acltest"
	"github.com/Navaladi2019/TicketingSystem/internal/entitytypes"
	"github.com/Navaladi2019/TicketingSystem/internal/numberformats"
	"github.com/Navaladi2019/TicketingSystem/internal/records/numbering"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// branchSchema is schemaV1 with branch: required, immutable, an enum of two
// values. Its variants below each break one §3.4 rule.
func branchSchema(required, immutable bool, enum string) string {
	req := `"title", "priority"`
	if required {
		req += `, "branch"`
	}
	imm := ""
	if immutable {
		imm = `, "x-nava-immutable": true`
	}
	return fmt.Sprintf(`{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "type": "object",
  "additionalProperties": false,
  "required": [%s],
  "properties": {
    "title": {"type": "string", "minLength": 1},
    "status": {"type": "string", "enum": ["open", "closed"]},
    "priority": {"type": "string", "enum": ["low", "high"], "default": "low"},
    "tags": {"type": "array", "items": {"type": "string"}},
    "requester": {"type": "string", "format": "uuid"},
    "summary": {"type": "string"},
    "branch": {"type": "string"%s%s}
  }
}`, req, enum, imm)
}

const twoBranches = `, "enum": ["bangalore", "chennai"]`

// branchCodes maps both branches of twoBranches.
func branchCodes() map[string]map[string]string {
	return map[string]map[string]string{"branch": {"bangalore": "BLR", "chennai": "MAA"}}
}

// createFormat stores a number format of the tenant and returns its id.
func createFormat(t *testing.T, e env, f tenantFixture, ff numbering.Format) uuid.UUID {
	t.Helper()
	c, err := numbering.CompileFormat(ff)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := json.Marshal(ff)
	if err != nil {
		t.Fatal(err)
	}
	var id uuid.UUID
	inTx(t, e, f.id, func(tx pgx.Tx) error {
		v, err := numberformats.Store{}.Create(context.Background(), tx, f.id, numberformats.NewInput{
			Key: fmt.Sprintf("fmt_%d", time.Now().UnixNano()), Document: doc, Compiled: c, CreatedBy: f.principal.PrincipalID,
		})
		if err != nil {
			return err
		}
		id = v.ID
		return nil
	})
	return id
}

// publishWith publishes the incident type with schema, linking ref (nil:
// keep the link), and returns Publish's error.
func publishWith(t *testing.T, e env, f tenantFixture, mode string, schema string, ref *entitytypes.FormatRef) error {
	t.Helper()
	d := definition(schema)
	if mode == "gapless" {
		d = gaplessDefinition(d)
	}
	change := entitytypes.NumberFormatChange{}
	if ref != nil {
		change = entitytypes.NumberFormatChange{Set: true, Ref: ref}
	}
	return entitytypesPublish(e, f, entitytypes.PublishInput{
		Key: entityKey, PublishedBy: f.principal.PrincipalID, Definition: d, NumberFormat: change,
	})
}

func entitytypesPublish(e env, f tenantFixture, in entitytypes.PublishInput) error {
	return inTxErr(e, f.id, func(tx pgx.Tx) error {
		_, err := entitytypes.Store{}.Publish(context.Background(), tx, f.id, in)
		return err
	})
}

// seedBranchType is a fresh tenant whose incident type, in mode, has the
// branch property that meets every §3.4 rule.
func seedBranchType(t *testing.T, e env, mode string) tenantFixture {
	t.Helper()
	d := definition(branchSchema(true, true, twoBranches))
	if mode == "gapless" {
		d = gaplessDefinition(d)
	}
	return seedTenantWith(t, e, d)
}

// AC: the ADR example renders VISA/BLR/26/01/11 (here under INC), and two
// branches count independently in one epoch and month, on both paths. The
// scope keys carry the code after the date part; period_end is the month's.
func TestFieldTokenBranchesHaveIndependentSequences(t *testing.T) {
	for _, mode := range modes {
		t.Run(mode, func(t *testing.T) {
			e := migrated(t)
			f := seedBranchType(t, e, mode)
			id := createFormat(t, e, f, numbering.Format{Template: "{prefix}/{field:branch}/{yy}/{seq:2}/{MM}",
				Overflow: numbering.Refuse, Fields: branchCodes()})
			if err := publishWith(t, e, f, mode, branchSchema(true, true, twoBranches), &entitytypes.FormatRef{ID: id, Version: 1}); err != nil {
				t.Fatalf("link: %v", err)
			}
			freezeClock(t, &e, time.Date(2026, 11, 11, 9, 30, 0, 0, time.UTC))
			p := newPipeline(e, nil)
			var got []string
			for _, b := range []string{"bangalore", "bangalore", "chennai", "bangalore", "chennai"} {
				got = append(got, mustCreate(t, e, p, f, map[string]any{"title": "t", "branch": b}).Number)
			}
			want := []string{"INC/BLR/26/01/11", "INC/BLR/26/02/11", "INC/MAA/26/01/11", "INC/BLR/26/03/11", "INC/MAA/26/02/11"}
			if fmt.Sprint(got) != fmt.Sprint(want) {
				t.Fatalf("numbers = %v, want %v", got, want)
			}
			cs := counters(t, e, f)
			end := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
			if len(cs) != 2 || cs[0].key != "e1|d:2611|f:BLR" || cs[0].next != 4 || cs[1].key != "e1|d:2611|f:MAA" || cs[1].next != 3 ||
				cs[0].periodEnd == nil || !cs[0].periodEnd.Equal(end) || cs[1].periodEnd == nil || !cs[1].periodEnd.Equal(end) {
				t.Fatalf("counters = %+v, want BLR at 4 and MAA at 3, both ending %v", cs, end)
			}
		})
	}
}

// AC (§4.3): a field-only scope has period_end NULL, so it is never purged.
func TestFieldOnlyScopeIsNeverPurged(t *testing.T) {
	for _, mode := range modes {
		t.Run(mode, func(t *testing.T) {
			e := migrated(t)
			f := seedBranchType(t, e, mode)
			id := createFormat(t, e, f, numbering.Format{Template: "{prefix}-{field:branch}-{seq:3}", Overflow: numbering.Grow, Fields: branchCodes()})
			if err := publishWith(t, e, f, mode, branchSchema(true, true, twoBranches), &entitytypes.FormatRef{ID: id, Version: 1}); err != nil {
				t.Fatalf("link: %v", err)
			}
			p := newPipeline(e, nil)
			a := mustCreate(t, e, p, f, map[string]any{"title": "t", "branch": "chennai"})
			b := mustCreate(t, e, p, f, map[string]any{"title": "t", "branch": "bangalore"})
			if a.Number != "INC-MAA-001" || b.Number != "INC-BLR-001" {
				t.Fatalf("numbers %s, %s; want INC-MAA-001, INC-BLR-001", a.Number, b.Number)
			}
			cs := counters(t, e, f)
			if len(cs) != 2 || cs[0].key != "e1|f:BLR" || cs[1].key != "e1|f:MAA" || cs[0].periodEnd != nil || cs[1].periodEnd != nil {
				t.Fatalf("counters = %+v, want e1|f:BLR and e1|f:MAA with no period_end", cs)
			}
		})
	}
}

// AC: an unmapped enum value at create is impossible because the publish
// refuses it; so is every other §3.4 rule, each named with its field. A
// refused publish writes no version and no epoch, and the type keeps its
// default numbering.
func TestFieldTokenPublishRules(t *testing.T) {
	e := migrated(t)
	for _, tc := range []struct {
		name   string
		schema string
		masks  []authz.Mask
		rule   string
	}{
		{"not required", branchSchema(false, true, twoBranches), nil, entitytypes.RuleRequired},
		{"not immutable", branchSchema(true, false, twoBranches), nil, entitytypes.RuleImmutable},
		{"no enum", branchSchema(true, true, ""), nil, entitytypes.RuleEnum},
		{"an unmapped enum value", branchSchema(true, true, `, "enum": ["bangalore", "chennai", "delhi"]`), nil, entitytypes.RuleEnum},
		{"masked", branchSchema(true, true, twoBranches), []authz.Mask{{Field: "branch"}}, entitytypes.RuleMasked},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := seedTenantWith(t, e, definition(tc.schema))
			if tc.masks != nil {
				inTx(t, e, f.id, func(tx pgx.Tx) error {
					_, err := acltest.PublishPolicy(context.Background(), tx, entityKey, []authz.Rule{acltest.AllowUsers(f.principal.PrincipalID)}, tc.masks)
					return err
				})
			}
			id := createFormat(t, e, f, numbering.Format{Template: "{prefix}-{field:branch}-{seq:3}", Overflow: numbering.Refuse, Fields: branchCodes()})
			err := publishWith(t, e, f, "gaps", tc.schema, &entitytypes.FormatRef{ID: id, Version: 1})
			var fte *entitytypes.FieldTokenError
			if !errors.As(err, &fte) || fte.Rule != tc.rule || fte.Field != "branch" {
				t.Fatalf("publish = %v, want a FieldTokenError %s on branch", err, tc.rule)
			}
			var versions, epochs int
			if err := e.super.QueryRow(context.Background(), `SELECT
  (SELECT count(*) FROM entity_definition_versions WHERE tenant_id = $1),
  (SELECT count(*) FROM numbering_epochs WHERE tenant_id = $1)`, f.id).Scan(&versions, &epochs); err != nil {
				t.Fatal(err)
			}
			if versions != 1 || epochs != 0 {
				t.Errorf("after a refused publish: %d versions, %d epochs; want 1 and 0", versions, epochs)
			}
		})
	}
}

// A publish that keeps the link is checked too: adding an enum value the
// mapping lacks is refused, so a later create cannot meet it.
func TestFieldTokenKeptLinkIsRechecked(t *testing.T) {
	e := migrated(t)
	f := seedBranchType(t, e, "gaps")
	id := createFormat(t, e, f, numbering.Format{Template: "{prefix}-{field:branch}-{seq:3}", Overflow: numbering.Refuse, Fields: branchCodes()})
	if err := publishWith(t, e, f, "gaps", branchSchema(true, true, twoBranches), &entitytypes.FormatRef{ID: id, Version: 1}); err != nil {
		t.Fatalf("link: %v", err)
	}
	err := publishWith(t, e, f, "gaps", branchSchema(true, true, `, "enum": ["bangalore", "chennai", "delhi"]`), nil)
	var fte *entitytypes.FieldTokenError
	if !errors.As(err, &fte) || fte.Rule != entitytypes.RuleEnum {
		t.Fatalf("publish adding delhi = %v, want a FieldTokenError enum", err)
	}
}

// N1 (P6-03 review): the stored epoch {prefix}-{field:branch}-… has head
// INC- followed by a code, so a new epoch with head INC-X clashes (branch
// could map to X…); a stored date epoch with the same head INC- continues
// with digits only, so INC-X is disjoint from it. The registry stores the
// head text only; the next-token set comes from the epoch's snapshot.
func TestFieldTokenDisjointnessReadsTheStoredNextSet(t *testing.T) {
	e := migrated(t)
	link := func(f tenantFixture, ff numbering.Format) error {
		id := createFormat(t, e, f, ff)
		return publishWith(t, e, f, "gaps", branchSchema(true, true, twoBranches), &entitytypes.FormatRef{ID: id, Version: 1})
	}
	letterAfterDash := numbering.Format{Template: "{prefix}-X{seq:4}", Overflow: numbering.Grow}

	f := seedBranchType(t, e, "gaps")
	if err := link(f, numbering.Format{Template: "{prefix}-{field:branch}-{seq:3}", Overflow: numbering.Refuse, Fields: branchCodes()}); err != nil {
		t.Fatalf("link field format: %v", err)
	}
	var ov *entitytypes.OverlapError
	if err := link(f, letterAfterDash); !errors.As(err, &ov) || ov.Template != "{prefix}-{field:branch}-{seq:3}" {
		t.Fatalf("INC-X after a field epoch = %v, want an overlap naming it", err)
	}

	g := seedBranchType(t, e, "gaps")
	if err := link(g, numbering.Format{Template: "{prefix}-{yyyy}-{seq:3}", Overflow: numbering.Grow}); err != nil {
		t.Fatalf("link date format: %v", err)
	}
	if err := link(g, letterAfterDash); err != nil {
		t.Fatalf("INC-X after a date epoch = %v, want it disjoint", err)
	}
}

// inTxErr is inTx returning the error instead of failing the test.
func inTxErr(e env, tenant uuid.UUID, fn func(pgx.Tx) error) error {
	return tenancy.InTenantTx(context.Background(), e.app, tenant, fn)
}

// TICK-680 review: a tenant adds a branch after the first publish. The
// mapping is not part of the compiled identity (ADR-005 §3.3), so linking a
// format version that maps the new branch keeps epoch 1 and its counters:
// BLR continues at 02 and HYD starts at 01, and no second epoch is taken.
func TestFieldTokenNewBranchKeepsTheEpoch(t *testing.T) {
	for _, mode := range modes {
		t.Run(mode, func(t *testing.T) {
			e := migrated(t)
			f := seedBranchType(t, e, mode)
			const template = "{prefix}/{field:branch}/{seq:2}"
			id := createFormat(t, e, f, numbering.Format{Template: template, Overflow: numbering.Refuse, Fields: branchCodes()})
			if err := publishWith(t, e, f, mode, branchSchema(true, true, twoBranches), &entitytypes.FormatRef{ID: id, Version: 1}); err != nil {
				t.Fatalf("link v1: %v", err)
			}
			p := newPipeline(e, nil)
			if a, b := mustCreate(t, e, p, f, map[string]any{"title": "t", "branch": "bangalore"}).Number,
				mustCreate(t, e, p, f, map[string]any{"title": "t", "branch": "chennai"}).Number; a != "INC/BLR/01" || b != "INC/MAA/01" {
				t.Fatalf("first numbers %s, %s; want INC/BLR/01, INC/MAA/01", a, b)
			}

			// The new branch in the enum, mapped by the format's version 2.
			three := `, "enum": ["bangalore", "chennai", "hyderabad"]`
			codes := branchCodes()
			codes["branch"]["hyderabad"] = "HYD"
			ff := numbering.Format{Template: template, Overflow: numbering.Refuse, Fields: codes}
			c, err := numbering.CompileFormat(ff)
			if err != nil {
				t.Fatal(err)
			}
			doc, err := json.Marshal(ff)
			if err != nil {
				t.Fatal(err)
			}
			inTx(t, e, f.id, func(tx pgx.Tx) error {
				_, err := numberformats.Store{}.Publish(context.Background(), tx, f.id, numberformats.PublishInput{
					ID: id, Document: doc, Compiled: c, CreatedBy: f.principal.PrincipalID, ExpectedVersion: []int{1},
				})
				return err
			})
			if err := publishWith(t, e, f, mode, branchSchema(true, true, three), &entitytypes.FormatRef{ID: id, Version: 2}); err != nil {
				t.Fatalf("link v2 with the new branch: %v", err)
			}
			var epochs int
			var snap string
			if err := e.super.QueryRow(context.Background(), `SELECT
  (SELECT count(*) FROM numbering_epochs WHERE tenant_id = $1),
  (SELECT v.number_compiled::text FROM entity_definitions d
     JOIN entity_definition_versions v ON v.tenant_id = d.tenant_id AND v.definition_id = d.id AND v.version = d.current_version
   WHERE d.tenant_id = $1 AND d.key = $2)`, f.id, entityKey).Scan(&epochs, &snap); err != nil {
				t.Fatal(err)
			}
			var pinned numbering.Compiled
			if err := json.Unmarshal([]byte(snap), &pinned); err != nil {
				t.Fatal(err)
			}
			if epochs != 1 || pinned.Epoch != 1 || pinned.Fields["branch"]["hyderabad"] != "HYD" {
				t.Fatalf("after v2: %d epoch rows, pinned epoch %d, mapping %v; want one epoch, epoch 1, HYD mapped", epochs, pinned.Epoch, pinned.Fields)
			}

			if a, b := mustCreate(t, e, p, f, map[string]any{"title": "t", "branch": "bangalore"}).Number,
				mustCreate(t, e, p, f, map[string]any{"title": "t", "branch": "hyderabad"}).Number; a != "INC/BLR/02" || b != "INC/HYD/01" {
				t.Fatalf("after the new branch: %s, %s; want INC/BLR/02, INC/HYD/01", a, b)
			}
			cs := counters(t, e, f)
			if len(cs) != 3 || cs[0].key != "e1|f:BLR" || cs[0].next != 3 || cs[1].key != "e1|f:HYD" || cs[1].next != 2 || cs[2].key != "e1|f:MAA" {
				t.Fatalf("counters = %+v, want e1|f:BLR at 3, e1|f:HYD at 2, e1|f:MAA", cs)
			}
		})
	}
}
