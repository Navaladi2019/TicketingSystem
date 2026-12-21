package authz

import (
	"context"
	"fmt"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// The impact of an access draft (ADR-012-A1 A1-9, TICK-1421): how many users
// of the tenant hold each op, and from how many each masked field is hidden,
// under the published policy and under the draft. It reads the directory
// (principals, group_members) only: no record, no share, no comment.
//
// A policy's answer for a user depends on the groups the two versions name,
// on whether a version names the user, and on the record. So users are folded
// by class, not one by one: one class per distinct set of direct memberships
// projected onto the named groups, and one per named user. The planner runs
// once per class and version, and its answer counts for the whole class.

// DefaultImpactSets is how many distinct membership sets are folded before
// the counts fall back to one fold per named group (SP-T2, TICK-1416: 256
// sets take about 0.6 s).
const DefaultImpactSets = 256

// OpCounts is how many users hold an op on every record, on the records a
// condition picks, or on none.
type OpCounts struct {
	All         int `json:"all"`
	Conditional int `json:"conditional"`
	None        int `json:"none"`
}

// OpImpact is an op's counts under the published policy and under the draft.
type OpImpact struct {
	Before OpCounts `json:"before"`
	After  OpCounts `json:"after"`
}

// HiddenCount is how many users may not read (or write) a field.
type HiddenCount struct {
	HiddenFrom int `json:"hidden_from"`
}

// MaskImpact is the effect on one masked field and op (read or write).
type MaskImpact struct {
	Field  string      `json:"field"`
	Op     string      `json:"op"`
	Before HiddenCount `json:"before"`
	After  HiddenCount `json:"after"`
}

// Impact is what a draft changes, in numbers of users of the tenant. When
// Approximate is set, a user in several named groups is counted once per
// group, as if it had that group only: counts may add up to more than
// PrincipalsTotal, and a policy that needs two groups reads as none.
type Impact struct {
	Approximate     bool                `json:"approximate"`
	PrincipalsTotal int                 `json:"principals_total"`
	Ops             map[string]OpImpact `json:"ops"`
	// Masks has a read and a write entry for every field either version
	// masks, sorted by field.
	Masks []MaskImpact `json:"masks"`
}

// memberSet is a class of users the two versions cannot tell apart.
type memberSet struct {
	groups []uuid.UUID // the named groups they are in
	// anyGroup: they are in some group, looked up only for a my_groups leaf,
	// which holds on the records of any group they are in, named or not.
	anyGroup bool
	user     uuid.UUID // the named user, Nil for a class of others
	count    int
}

// unnamed stands for the id of a user, or of a group, that no version names.
func unnamed() uuid.UUID { return uuid.Max }

func (s memberSet) principal() identity.Principal {
	p := identity.Principal{PrincipalID: s.user, Kind: identity.PrincipalKindUser, Groups: s.groups}
	if p.PrincipalID == uuid.Nil {
		p.PrincipalID = unnamed()
	}
	if len(p.Groups) == 0 && s.anyGroup {
		p.Groups = []uuid.UUID{unnamed()}
	}
	return p
}

func impactOps() []string { return []string{OpRead, OpWrite, OpInternal, OpTransition} }

// grant is what a policy gives a user for an op.
type grant uint8

const (
	grantNone grant = iota
	grantConditional
	grantAll
)

// grants folds pol for p, one planner pass for every op. It plans without a
// binding (a probe plan), so an under leaf is always conditional: whether the
// user has units is not looked up (A1-9).
func grants(pol *Policy, p identity.Principal) map[string]grant {
	out := map[string]grant{}
	if pol == nil {
		return out
	}
	pl := newPlanner(pol.Document, p)
	pl.probe = true
	for _, np := range pol.Document.Policies {
		pp := pl.policy(np)
		if pp.err != nil || pp.tree.op == pFalse {
			continue
		}
		g := grantConditional
		if pp.tree.op == pTrue {
			g = grantAll
		}
		for _, op := range np.Ops {
			out[op] = max(out[op], g)
		}
	}
	return out
}

func (c *OpCounts) add(g grant, n int) {
	switch g {
	case grantAll:
		c.All += n
	case grantConditional:
		c.Conditional += n
	case grantNone:
		c.None += n
	}
}

// foldImpact counts the sets under both policies. A nil policy grants and
// masks nothing. The caller sets Approximate and PrincipalsTotal. It stops
// with ctx's error when ctx ends between two sets.
func foldImpact(ctx context.Context, before, after *Policy, sets []memberSet) (*Impact, error) {
	ops := make(map[string]OpImpact, len(impactOps()))
	masks := maskedFieldImpacts(before, after)
	for _, op := range impactOps() {
		ops[op] = OpImpact{}
	}
	for _, s := range sets {
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("authz: fold impact: %w", err)
		}
		p := s.principal()
		was, is := grants(before, p), grants(after, p)
		for _, op := range impactOps() {
			o := ops[op]
			o.Before.add(was[op], s.count)
			o.After.add(is[op], s.count)
			ops[op] = o
		}
		for i := range masks {
			m := &masks[i]
			allowed := Readable
			if m.Op == OpWrite {
				allowed = Writable
			}
			if !allowed(before, p, m.Field) {
				m.Before.HiddenFrom += s.count
			}
			if !allowed(after, p, m.Field) {
				m.After.HiddenFrom += s.count
			}
		}
	}
	return &Impact{Ops: ops, Masks: masks}, nil
}

// maskedFieldImpacts is an empty entry per field either policy masks and op.
func maskedFieldImpacts(pols ...*Policy) []MaskImpact {
	var fields []string
	for _, pol := range pols {
		if pol == nil {
			continue
		}
		for _, m := range pol.Masks {
			fields = append(fields, m.Field)
		}
	}
	slices.Sort(fields)
	out := []MaskImpact{}
	for _, f := range slices.Compact(fields) {
		out = append(out, MaskImpact{Field: f, Op: OpRead}, MaskImpact{Field: f, Op: OpWrite})
	}
	return out
}

// eachLeaf calls f on every leaf of the policies' conditions and whens.
func eachLeaf(f func(Node), pols ...*Policy) {
	var walk func(n Node)
	walk = func(n Node) {
		switch n.Kind() {
		case NodeAll:
			for _, k := range n.All {
				walk(k)
			}
		case NodeAny:
			for _, k := range n.Any {
				walk(k)
			}
		case NodeNot:
			walk(*n.Not)
		default:
			f(n)
		}
	}
	for _, pol := range pols {
		if pol == nil {
			continue
		}
		for _, c := range pol.Document.Conditions {
			walk(c.Expr)
		}
		for _, np := range pol.Document.Policies {
			walk(np.When)
		}
	}
}

// namedIDs is every group and user the policies name in a member_of or in a
// mask, sorted and without repeats.
func namedIDs(pols ...*Policy) (groups, users []uuid.UUID) {
	eachLeaf(func(n Node) {
		if n.Kind() == NodeMemberOf {
			groups = append(groups, n.MemberOf.Groups...)
			users = append(users, n.MemberOf.Users...)
		}
	}, pols...)
	for _, pol := range pols {
		if pol == nil {
			continue
		}
		for _, m := range pol.Masks {
			groups = append(append(groups, m.Read.Groups...), m.Write.Groups...)
			users = append(append(users, m.Read.Users...), m.Write.Users...)
		}
	}
	return sortedIDs(groups), sortedIDs(users)
}

// readsMyGroups reports whether any policy has a my_groups leaf.
func readsMyGroups(pols ...*Policy) bool {
	found := false
	eachLeaf(func(n Node) {
		found = found || n.Kind() == NodeCmp && n.Cmp.Caller == CallerMyGroups
	}, pols...)
	return found
}

// impactUserSQL is who is counted: the tenant's people. An integration is no
// user, and a tombstoned principal has left the directory.
const impactUserSQL = `p.tenant_id = $1 AND p.kind = 'user' AND p.deleted_at IS NULL`

// anyGroupSQL: the principal is in some group, the direct memberships
// principalSQL (internal/identity/pgstore) gives a signed-in user. It is
// looked up only when $4 says a version has a my_groups leaf.
const anyGroupSQL = `$4::boolean AND EXISTS (SELECT 1 FROM group_members x WHERE x.tenant_id = p.tenant_id AND x.principal_id = p.id)`

// namedMembersSQL is the users' direct memberships projected onto the named
// groups $2, one row per user that has one.
const namedMembersSQL = `(
    SELECT gm.principal_id, array_agg(gm.group_id ORDER BY gm.group_id) AS groups
    FROM group_members gm
    WHERE gm.tenant_id = $1 AND gm.group_id = ANY($2::uuid[])
    GROUP BY gm.principal_id)`

// namedUsersSQL is the named users ($3) the tenant has, each with its set.
const namedUsersSQL = `
SELECT p.id, COALESCE(m.groups, '{}'), (` + anyGroupSQL + `)
FROM principals p LEFT JOIN ` + namedMembersSQL + ` m ON m.principal_id = p.id
WHERE ` + impactUserSQL + ` AND p.id = ANY($3::uuid[])`

// memberSetsSQL is the distinct sets of every other user, at most $5.
const memberSetsSQL = `
SELECT COALESCE(m.groups, '{}') AS groups, m.groups IS NOT NULL OR (` + anyGroupSQL + `) AS any_group, count(*)
FROM principals p LEFT JOIN ` + namedMembersSQL + ` m ON m.principal_id = p.id
WHERE ` + impactUserSQL + ` AND p.id <> ALL($3::uuid[])
GROUP BY 1, 2
LIMIT $5`

// groupSetsSQL is the fallback above the cap: the other users of each named
// group, then those in none of them.
const groupSetsSQL = `
SELECT ARRAY[gm.group_id], true, count(*)
FROM group_members gm JOIN principals p ON p.tenant_id = gm.tenant_id AND p.id = gm.principal_id
WHERE gm.tenant_id = $1 AND gm.group_id = ANY($2::uuid[]) AND ` + impactUserSQL + ` AND p.id <> ALL($3::uuid[])
GROUP BY gm.group_id
UNION ALL
SELECT '{}'::uuid[], (` + anyGroupSQL + `), count(*)
FROM principals p
WHERE ` + impactUserSQL + ` AND p.id <> ALL($3::uuid[])
  AND NOT EXISTS (SELECT 1 FROM group_members gm WHERE gm.tenant_id = p.tenant_id AND gm.principal_id = p.id AND gm.group_id = ANY($2::uuid[]))
GROUP BY 2`

const countUsersSQL = `SELECT count(*) FROM principals p WHERE ` + impactUserSQL

// ImpactSets is what an impact is counted from: the two policies and the
// classes of users they can tell apart. It holds no transaction.
type ImpactSets struct {
	before, after *Policy
	sets          []memberSet
	approximate   bool
	total         int
}

// ReadImpactSets reads what Fold needs to count what replacing before (nil
// for none published) with after changes for the users of the transaction's
// tenant. Both policies carry their computed category masks (CategoryMasks).
// maxSets is the cap on membership sets, DefaultImpactSets when not positive;
// above it the counts are approximate. It only reads, and reads no record.
func ReadImpactSets(ctx context.Context, tx pgx.Tx, before, after *Policy, maxSets int) (*ImpactSets, error) {
	tenant, err := tenancy.TenantOf(ctx, tx)
	if err != nil {
		return nil, fmt.Errorf("authz: %w", err)
	}
	if maxSets <= 0 {
		maxSets = DefaultImpactSets
	}
	groups, users := namedIDs(before, after)
	g, u, other := UUIDTexts(groups), UUIDTexts(users), readsMyGroups(before, after)

	rows, err := tx.Query(ctx, namedUsersSQL, tenant, g, u, other)
	if err != nil {
		return nil, fmt.Errorf("authz: read named users: %w", err)
	}
	named, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (memberSet, error) {
		s := memberSet{count: 1}
		err := r.Scan(&s.user, &s.groups, &s.anyGroup)
		return s, err
	})
	if err != nil {
		return nil, fmt.Errorf("authz: read named users: %w", err)
	}
	sets, err := readSets(ctx, tx, memberSetsSQL, tenant, g, u, other, maxSets+1)
	if err != nil {
		return nil, err
	}
	approximate := len(sets) > maxSets
	total := len(named)
	if approximate {
		if sets, err = readSets(ctx, tx, groupSetsSQL, tenant, g, u, other); err != nil {
			return nil, err
		}
		if err := tx.QueryRow(ctx, countUsersSQL, tenant).Scan(&total); err != nil {
			return nil, fmt.Errorf("authz: count users: %w", err)
		}
	} else {
		for _, s := range sets {
			total += s.count
		}
	}
	return &ImpactSets{before: before, after: after, sets: append(named, sets...), approximate: approximate, total: total}, nil
}

// Fold counts the impact: CPU only, so it runs after the transaction, where
// it holds no connection. It stops with ctx's error when ctx ends.
func (s *ImpactSets) Fold(ctx context.Context) (*Impact, error) {
	out, err := foldImpact(ctx, s.before, s.after, s.sets)
	if err != nil {
		return nil, err
	}
	out.Approximate, out.PrincipalsTotal = s.approximate, s.total
	return out, nil
}

func readSets(ctx context.Context, tx pgx.Tx, sql string, args ...any) ([]memberSet, error) {
	rows, err := tx.Query(ctx, sql, args...)
	if err != nil {
		return nil, fmt.Errorf("authz: read membership sets: %w", err)
	}
	sets, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (s memberSet, err error) {
		err = r.Scan(&s.groups, &s.anyGroup, &s.count)
		return s, err
	})
	if err != nil {
		return nil, fmt.Errorf("authz: read membership sets: %w", err)
	}
	return sets, nil
}

// Policy is p as the planner and the masks read it; nil for nil.
func (p *Published) Policy(entityKey string) *Policy {
	if p == nil {
		return nil
	}
	return &Policy{Version: p.Version, EntityType: entityKey, Document: p.Document, Masks: p.Masks}
}

// ClassifyDraft is ClassifyChange of publishing draft over cur, nil for none
// published, as the two-person gate classifies it (twoperson.go).
func ClassifyDraft(cur *Published, draft *Prepared) Change {
	if cur == nil {
		return ClassifyChange(nil, draft)
	}
	return ClassifyChange(cur.prepared(0), draft)
}
