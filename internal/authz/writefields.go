package authz

import (
	"context"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/identity"
)

// Write fields (ADR-010-A7): a write policy may list the fields it lets its
// subject write. The list is checked in Go only, on a row a write policy
// admits; it never reaches a list's SQL.

// covers reports whether the policy lets its subject write field.
func (pp plannedPolicy) covers(field string) bool {
	return pp.fields == nil || slices.Contains(pp.fields, field)
}

// checkWrite decides a write of the properties written that p makes on rows:
// the row after the write and, on an update, the row before. Every row must be
// admitted by some write policy, else ErrForbidden. Then every written field
// must be covered on every row, by any policy that admits that row, else
// *ErrFieldNotWritable with the uncovered fields, sorted. The rows are decided
// apart, as the row check pairs them, so with no fields in pol this is the row
// check alone, and a policy added to pol never takes a right away.
func checkWrite(pol *Policy, p identity.Principal, rows []Row, written []string) error {
	var bad []string
	for _, r := range rows {
		planned := planRow(pol, p, OpWrite, r)
		countVoided(pol, planned)
		admitting := slices.DeleteFunc(planned, func(pp plannedPolicy) bool { return pp.err != nil || !pp.tree.eval(r) })
		if len(admitting) == 0 {
			return ErrForbidden
		}
		bad = append(bad, uncovered(admitting, written)...)
	}
	if len(bad) == 0 {
		return nil
	}
	slices.Sort(bad)
	return &ErrFieldNotWritable{Fields: slices.Compact(bad)}
}

// uncovered lists those of fields that no policy of planned covers.
func uncovered(planned []plannedPolicy, fields []string) []string {
	var out []string
	for _, f := range fields {
		if !slices.ContainsFunc(planned, func(pp plannedPolicy) bool { return pp.covers(f) }) {
			out = append(out, f)
		}
	}
	return out
}

// WritableFields lists, in order, those of fields that p may write on at least
// some record under pol, as far as the policy alone tells (ADR-010-A7 A7-6):
// the masks let p write the field, and a valid write policy that is not false
// for p whatever the record covers it. Like Ops it is a hint for a screen,
// never a check. A nil policy gives none.
func WritableFields(ctx context.Context, tx pgx.Tx, pol *Policy, p identity.Principal, fields []string) ([]string, error) {
	pol, err := ResolveUnder(ctx, tx, pol, p)
	if err != nil {
		return nil, err
	}
	return writableOf(pol, p, fields), nil
}

// writableOf is WritableFields on a policy already bound for p. It counts no
// voided policy: Ops, which a screen asks with it, does.
func writableOf(pol *Policy, p identity.Principal, fields []string) []string {
	granting := slices.DeleteFunc(plan(pol, p, OpWrite), func(pp plannedPolicy) bool { return pp.err != nil })
	out := []string{}
	for _, f := range fields {
		if Writable(pol, p, f) && len(uncovered(granting, []string{f})) == 0 {
			out = append(out, f)
		}
	}
	return out
}
