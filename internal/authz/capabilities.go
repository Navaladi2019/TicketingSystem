package authz

import (
	"context"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
)

// OpCreate is the capability to create a record. No rule grants it by name: a
// create is checked with the write op on the row as it would be stored
// (CanWrite with no before row).
const OpCreate = "create"

// NewRecordShape is what the pipeline fixes about a record it is about to
// create: its initial state and the entity type's fixed-column mapping
// (property to column).
type NewRecordShape struct {
	InitialState string
	FixedColumns map[string]string
}

// Ops lists what p can do on at least one record under pol, in the order
// read, create, write, internal (ADR-013 D5). It plans with the same planner
// Allows and CompileOp use, so it changes no rule and returns no rule text.
// write and internal need read as well, because the pipeline refuses either on
// a record the caller cannot read. It is a hint for a screen, never a check:
// every request is still authorized on its own row. A nil policy allows
// nothing.
func Ops(ctx context.Context, tx pgx.Tx, pol *Policy, p identity.Principal, shape NewRecordShape) ([]string, error) {
	pol, err := ResolveUnder(ctx, tx, pol, p)
	if err != nil {
		return nil, err
	}
	return opsOf(pol, p, shape), nil
}

// opsOf is Ops on a policy already bound for p.
func opsOf(pol *Policy, p identity.Principal, shape NewRecordShape) []string {
	granting := func(op string) []plannedPolicy {
		planned := plan(pol, p, op)
		// Counts a voided policy once per op (up to three per call), like CanWrite.
		countVoided(pol, planned)
		return slices.DeleteFunc(planned, func(pp plannedPolicy) bool { return pp.err != nil })
	}
	read, write := len(granting(OpRead)) > 0, granting(OpWrite)
	out := []string{}
	if read {
		out = append(out, OpRead)
	}
	if slices.ContainsFunc(write, func(pp plannedPolicy) bool { return onNewRecord(pp.tree, shape) != never }) {
		out = append(out, OpCreate)
	}
	if read && len(write) > 0 {
		out = append(out, OpWrite)
	}
	if read && len(granting(OpInternal)) > 0 {
		out = append(out, OpInternal)
	}
	return out
}

// verdict is a planned node's value over every record a caller could create.
type verdict uint8

const (
	never  verdict = iota // false on every new record
	maybe                 // depends on what the caller sends
	always                // true on every new record
)

// onNewRecord folds n with what is known of a new record: it has no shares, it
// is in its initial state, the caller raised it (created_by, which only the
// guest's floor tests, against the caller), a column the type does not map is
// NULL, and its org unit is the requester's, so NULL with no requester column.
func onNewRecord(n pnode, shape NewRecordShape) verdict {
	mapped := func(column string) bool {
		for _, c := range shape.FixedColumns {
			if c == column {
				return true
			}
		}
		return false
	}
	switch n.op {
	case pTrue:
		return always
	case pFalse, pShared:
		return never
	case pCmp:
		if n.cond.column == metadata.ColumnState {
			if slices.Contains(n.cond.strs, shape.InitialState) {
				return always
			}
			return never
		}
		if n.cond.column == columnCreatedBy {
			return always
		}
		if !mapped(n.cond.column) {
			return never
		}
	case pUnder:
		if !mapped(metadata.ColumnRequesterID) {
			return never
		}
	case pNot:
		return always - onNewRecord(n.kids[0], shape)
	case pAll, pAny:
		out := onNewRecord(n.kids[0], shape)
		for _, k := range n.kids[1:] {
			if v := onNewRecord(k, shape); n.op == pAll {
				out = min(out, v)
			} else {
				out = max(out, v)
			}
		}
		return out
	}
	return maybe
}
