//go:build integration

package isolation

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
)

// i5FloorPrincipals is how many of each document's principals the external
// run checks in the database.
const i5FloorPrincipals = 10

const (
	i5RowFloor       = "I5 own-tickets floor (ADR-017 D1): for external callers CompileRead, ReadBranches, ReadList's page and count terms and authz.ResolveUnder equal {r | Allows(read, r)} and the reference, under everyone-may-read, shared, under and random documents; the list is one term and never AllRows; no other person's record is returned"
	i5RowFloorMutant = "I5 own-tickets floor mutant %s: the suite catches it"
)

// i5FloorMutants are the ADR's two mutants as list compilers, which read the
// plan the same person has as staff, and E4-1's: a guest with the customer's
// floor.
func i5FloorMutants() map[string]i5F2Compiler {
	staff := func(p identity.Principal) identity.Principal {
		p.Kind = identity.PrincipalKindUser
		return p
	}
	return map[string]i5F2Compiler{
		"floor_removed": func(c *i5F2Case, p identity.Principal, alias string, argBase int) (string, []any) {
			return authz.CompileRead(c.bound(staff(p)), staff(p), alias, argBase)
		},
		"guest_as_customer": func(c *i5F2Case, p identity.Principal, alias string, argBase int) (string, []any) {
			p.ExternalMethod = "email"
			return authz.CompileRead(c.bound(p), p, alias, argBase)
		},
		// A list with AllRows set drops the access predicate, so a floor
		// applied after it narrows nothing.
		"floor_after_all_rows": func(c *i5F2Case, p identity.Principal, alias string, argBase int) (string, []any) {
			if authz.ReadList(c.bound(staff(p)), staff(p), alias, argBase).AllRows {
				return "true", nil
			}
			return authz.CompileRead(c.bound(p), p, alias, argBase)
		},
	}
}

// TestI5FloorAgreement is CI-X3's database half.
func TestI5FloorAgreement(t *testing.T) {
	i5Quiet(t)
	seed, err := i5Seed()
	if err != nil {
		t.Fatal(err)
	}
	w, drawn := i5F2Generate(seed)
	cases := i5FloorCases(w, drawn, i5FloorPrincipals)
	add := func(name string, err error, detail string) {
		status := statusPass
		if err != nil {
			status, detail = statusFail, fmt.Sprintf("seed %d: %v", seed, err)
			t.Errorf("%s: %s", name, detail)
		}
		suite.addPath(pathResult{Path: Path{Name: name, Case: "I5"}, Status: status, Detail: detail})
	}
	err = i5InWorld(t, w, func(ctx context.Context, tx pgx.Tx) error {
		st, ferr := i5F2AgreeDB(ctx, tx, w, cases, i5F2Real, true)
		granted := 0
		if ferr == nil {
			granted, ferr = i5FloorLists(ctx, tx, w, cases)
		}
		switch {
		case ferr != nil:
		case st.split > 0:
			ferr = fmt.Errorf("%d external lists split into branches", st.split)
		case st.expanded == 0 || st.proper == 0:
			ferr = errors.New("the run does not discriminate")
		}
		add(i5RowFloor, ferr, fmt.Sprintf("seed %d: %d documents, %d checks agree, %d records granted, all the caller's own", seed, len(cases), st.checks, granted))
		for name, mutant := range i5FloorMutants() {
			_, merr := i5F2AgreeDB(ctx, tx, w, cases, mutant, false)
			var d *i5F2Disagreement
			if errors.As(merr, &d) {
				add(fmt.Sprintf(i5RowFloorMutant, name), nil, "caught: "+d.Error())
				continue
			}
			add(fmt.Sprintf(i5RowFloorMutant, name), fmt.Errorf("not caught (%w)", errors.Join(errors.New("no disagreement"), merr)), "")
		}
		return nil
	})
	if err != nil {
		add(i5RowFloor, fmt.Errorf("the run broke: %w", err), "")
	}
}

// i5FloorLists runs each external list's page and count terms and holds both
// to Allows, record by record, so the total equals the visible rows. It
// returns how many records were granted.
func i5FloorLists(ctx context.Context, tx pgx.Tx, w *i5World, cases []i5F2Case) (int, error) {
	granted := 0
	for ci := range cases {
		c := &cases[ci]
		for what, term := range map[string]func(authz.ListRead) string{
			"page":  func(lr authz.ListRead) string { return lr.Where },
			"count": func(lr authz.ListRead) string { return lr.CountWhere },
		} {
			fault := ""
			got, _, err := i5Select(ctx, tx, w, i5Case{Policy: c.Policy, Principals: c.Principals},
				func(_ *authz.Policy, p identity.Principal, alias string, argBase int) (string, []any) {
					lr := authz.ReadList(c.bound(p), p, alias, argBase)
					if f := i5FloorListFault(lr); f != "" {
						fault = f
						return "false", nil
					}
					return term(lr), lr.Args
				})
			if err != nil {
				return 0, fmt.Errorf("document #%d %s: %w", ci, what, err)
			}
			if fault != "" {
				return 0, fmt.Errorf("document #%d %s: %s", ci, what, fault)
			}
			for ki, p := range c.Principals {
				want := map[uuid.UUID]bool{}
				for _, rec := range w.Records {
					if _, _, ok := authz.Allows(c.bound(p), p, authz.OpRead, rec.row(p)); ok {
						want[rec.Row.ID] = true
						if rec.Row.RequesterID == nil || *rec.Row.RequesterID != p.PrincipalID {
							return 0, fmt.Errorf("document #%d principal #%d: record %s is not the caller's own", ci, ki, rec.Row.ID)
						}
						if i5Guest(p) && (rec.Row.CreatedBy == nil || *rec.Row.CreatedBy != p.PrincipalID) {
							return 0, fmt.Errorf("document #%d principal #%d: record %s was not raised by the guest", ci, ki, rec.Row.ID)
						}
					}
				}
				if len(got[ki]) != len(want) {
					return 0, fmt.Errorf("document #%d principal #%d %s: %d records, Allows %d", ci, ki, what, len(got[ki]), len(want))
				}
				for id := range got[ki] {
					if !want[id] {
						return 0, fmt.Errorf("document #%d principal #%d %s: record %s refused by Allows", ci, ki, what, id)
					}
				}
				granted += len(want)
			}
		}
	}
	if granted == 0 {
		return 0, errors.New("no external caller reads any record")
	}
	return granted, nil
}
