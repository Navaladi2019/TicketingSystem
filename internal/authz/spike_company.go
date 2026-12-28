package authz

// SPIKE (TICK-1919, RFC-059): the read floor's company arm inside plan().
// This branch is never merged. spRefold, spPrime and spCompanyLeaf are the
// Technical Architect's, moved here from spike_rfc059_test.go without a change
// (docs/adr/ADR-017/A1/critique/technical-architect-round1.md). Only
// spikeCompanyArm is new: it does for one planned policy what that test's
// spPlan does, so ReadListShaped renders both arms.

import (
	"slices"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/externalaccess"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
)

const spikeColShared = "shared_customer_id"

// spRefold is group()'s folding over already planned children.
func spRefold(op pop, kids []pnode) pnode {
	if op == pNot {
		k := kids[0]
		if k.isConst() {
			return constant(k.op == pFalse)
		}
		return pnode{op: pNot, kids: []pnode{k}}
	}
	absorb := pFalse
	if op == pAny {
		absorb = pTrue
	}
	var keep []pnode
	for _, k := range kids {
		switch {
		case k.op == absorb:
			return k
		case k.isConst():
		default:
			keep = append(keep, k)
		}
	}
	switch len(keep) {
	case 0:
		return constant(op == pAll)
	case 1:
		return keep[0]
	}
	return pnode{op: op, kids: keep}
}

// spPrime is P'. rfcText=true is the RFC's wording: only the caller:self
// requester leaf counts as true. rfcText=false evaluates every requester leaf
// at requester = me, which is what "as if it were their own" means.
// It never writes into n: planned trees share children through the memo.
func spPrime(n pnode, me uuid.UUID, rfcText bool) pnode {
	switch n.op {
	case pCmp:
		if n.cond.column != metadata.ColumnRequesterID {
			return n
		}
		if rfcText {
			if n.cond.scalar && n.cond.ids[0] == me {
				return constant(true)
			}
			return n
		}
		return constant(slices.Contains(n.cond.ids, me))
	case pAll, pAny, pNot:
		kids := make([]pnode, len(n.kids))
		for i, k := range n.kids {
			kids[i] = spPrime(k, me, rfcText)
		}
		return spRefold(n.op, kids)
	}
	return n
}

func spCompanyLeaf(k uuid.UUID) pnode {
	return pnode{op: pCmp, cond: plannedCond{column: spikeColShared, ids: []uuid.UUID{k}, scalar: true}, floored: true, isFloor: true}
}

// spikeCompanyArm is "shared_customer_id = K AND P'" for a policy whose own
// folded tree is t; ok is false when the caller has no K for pol's type, op is
// not read, or P' folds to false. A guest never has one.
func spikeCompanyArm(t pnode, pol *Policy, p identity.Principal, op string) (pnode, bool) {
	switch p.ExternalMethod {
	case externalaccess.MethodEmail, externalaccess.MethodOIDC:
	default:
		return pnode{}, false
	}
	if op != OpRead || p.SpikeCompany == uuid.Nil || !slices.Contains(p.SpikeSee, pol.EntityDefinitionID) {
		return pnode{}, false
	}
	switch pr := spPrime(t, p.PrincipalID, false); pr.op {
	case pFalse:
		return pnode{}, false
	case pTrue:
		return spCompanyLeaf(p.SpikeCompany), true
	default:
		return pnode{op: pAll, kids: []pnode{spCompanyLeaf(p.SpikeCompany), pr}, floored: true}, true
	}
}
