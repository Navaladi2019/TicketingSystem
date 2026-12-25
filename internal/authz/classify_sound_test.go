package authz

import (
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/identity"
)

// TestClassifyIsSound is ADR-012-A1 CI-1's soundness property (RFC-034 §6):
// whenever ClassifyChange answers narrowing, nobody can do under new what they
// could not under old, asked of the functions that enforce access (Allows,
// AllowsTo, checkWrite and the masks), not of the classifier's own rules. The
// documents are the agreement generator's, with under leaves, transition
// targets, write fields and masks; new is old after a few random edits, some
// narrowing, some widening, and neither labelled. One old in four then holds a
// document Prepare refuses today and the planner voids: what it granted no one,
// new must not be said to have been granted already.
func TestClassifyIsSound(t *testing.T) {
	t.Parallel()
	r := rand.New(rand.NewPCG(1418, 1))
	units := []uuid.UUID{utUnit(1), utUnit(2), utUnit(3)}
	groups := []uuid.UUID{ptGA(), ptGB(), ptGC()}
	var people []identity.Principal
	for _, p := range []identity.Principal{utMe(), ptLonely(), ptNoID(), {PrincipalID: ptOther(), Kind: identity.PrincipalKindUser, Groups: groups[2:]}, {PrincipalID: ptOther(), Kind: identity.PrincipalKindUser, Groups: groups}} {
		p.TenantID = utTenant()
		people = append(people, p)
	}
	rows := ptRandomRows(r, 6)
	for i := range rows {
		if i%2 == 0 {
			rows[i].OrgUnitID = ptRef(units[r.IntN(len(units))])
		}
	}
	below := map[uuid.UUID][]uuid.UUID{units[0]: {units[0]}, units[1]: {units[0], units[1]}, units[2]: {units[2]}}

	// 600 pairs keep the run near half a minute without the race detector; the
	// floors below scale with it.
	const pairs = 600
	kinds := map[ChangeKind]int{}
	gained, changed, voidGained := 0, 0, 0
	for range pairs {
		old := csDocument(r, units)
		nw := csClone(old)
		edits := 1 + r.IntN(3)
		for range edits {
			csEdit(r, nw, units, groups)
		}
		voided := r.IntN(4) == 0
		if voided {
			old = csVoid(r, old)
		}
		c := ClassifyChange(old, nw)
		kinds[c.Kind]++
		more, less := csGains(old, nw, people, rows, units[1:2], below), csGains(nw, old, people, rows, units[1:2], below)
		if more != "" {
			gained++
			if voided {
				voidGained++
			}
		}
		if c.Kind == ChangeNarrowing && less != "" {
			changed++
		}
		if c.Kind == ChangeNarrowing && more != "" {
			t.Fatalf("narrowing, but %s\nold %+v masks %+v\nnew %+v masks %+v", more, old.Document, old.MaskList, nw.Document, nw.MaskList)
		}
	}
	// The property is empty unless the edits reach both answers, and narrowing
	// changes that take something away.
	if kinds[ChangeNarrowing] < pairs/10 || gained < pairs/10 || changed < pairs/30 || voidGained < pairs/30 {
		t.Fatalf("kinds %v, %d changes gave someone access (%d over a voided old), %d narrowing ones took some: the generator is too weak", kinds, gained, voidGained, changed)
	}
	t.Logf("kinds %v, %d changes gave someone access (%d over a voided old), %d narrowing ones took some", kinds, gained, voidGained, changed)
}

// csGains describes one thing a person can do under b and not under a, "" when
// there is none.
func csGains(a, b *Prepared, people []identity.Principal, rows []Row, callerUnits []uuid.UUID, below map[uuid.UUID][]uuid.UUID) string {
	for i, p := range people {
		who := "person " + string(rune('0'+i))
		pa := BindUnder(&Policy{EntityType: "cs_sound", Document: a.Document, Masks: a.MaskList}, p, callerUnits, below)
		pb := BindUnder(&Policy{EntityType: "cs_sound", Document: b.Document, Masks: b.MaskList}, p, callerUnits, below)
		if Readable(pb, p, "salary") && !Readable(pa, p, "salary") {
			return who + " reads salary"
		}
		if Writable(pb, p, "salary") && !Writable(pa, p, "salary") {
			return who + " writes salary"
		}
		for _, row := range rows {
			for _, op := range []string{OpRead, OpWrite, OpInternal} {
				if _, _, ok := Allows(pb, p, op, row); ok {
					if _, _, was := Allows(pa, p, op, row); !was {
						return who + " gains " + op
					}
				}
			}
			for _, to := range []string{"open", "closed", "new"} {
				if _, _, ok := AllowsTo(pb, p, row, to); ok {
					if _, _, was := AllowsTo(pa, p, row, to); !was {
						return who + " gains transition to " + to
					}
				}
			}
			for _, f := range []string{"a", "b"} {
				if checkWrite(pb, p, []Row{row}, []string{f}) == nil && checkWrite(pa, p, []Row{row}, []string{f}) != nil {
					return who + " gains write of " + f
				}
			}
		}
	}
	return ""
}

func csDocument(r *rand.Rand, units []uuid.UUID) *Prepared {
	d := ptRandomDoc(r)
	if len(d.Policies) > 3 {
		d.Policies = d.Policies[:3]
	}
	for i := range d.Policies {
		p := &d.Policies[i]
		if r.IntN(3) == 0 {
			p.When = Node{All: []Node{{MemberOf: &MemberOf{Groups: []uuid.UUID{ptGA(), ptGC()}}}, {Ref: "open"}}}
		} else {
			p.When = utSprinkleUnder(r, p.When, units)
		}
		switch r.IntN(4) {
		case 0:
			p.Ops, p.To = []string{OpTransition}, []string{"open", "closed"}
		case 1:
			p.Ops, p.Fields = []string{OpWrite}, []string{"a"}
		case 2:
			p.Ops = []string{OpRead, OpWrite}
		}
	}
	d.Conditions = append(d.Conditions, Condition{Name: "open", Expr: Node{Cmp: &Cond{Column: "state", Op: CondIn, Values: []string{"open"}}}})
	out := &Prepared{Format: FormatV2, Document: d}
	for range r.IntN(3) {
		out.MaskList = append(out.MaskList, csMask(r))
	}
	return out
}

func csMask(r *rand.Rand) Mask {
	set := func() Subject {
		s := Subject{Users: []uuid.UUID{ptOther()}}
		for _, g := range []uuid.UUID{ptGA(), ptGB(), ptGC()} {
			if r.IntN(2) == 0 {
				s.Groups = append(s.Groups, g)
			}
		}
		return s
	}
	return Mask{Field: "salary", Read: set(), Write: set()}
}

// csClone copies everything csEdit changes in place.
func csClone(p *Prepared) *Prepared {
	c := *p
	c.Document.Conditions = slices.Clone(p.Document.Conditions)
	c.Document.Policies = slices.Clone(p.Document.Policies)
	c.MaskList = slices.Clone(p.MaskList)
	return &c
}

// csVoid returns p with content only the planner voids: a condition declared
// twice, or an eq with two values, in the condition or in one policy.
func csVoid(r *rand.Rand, p *Prepared) *Prepared {
	c := csClone(p)
	d := &c.Document
	last := len(d.Conditions) - 1
	twoValued := Node{Cmp: &Cond{Column: "state", Op: CondEq, Values: []string{"open", "closed"}}}
	k := r.IntN(3)
	if k == 2 && len(d.Policies) == 0 {
		k = 0
	}
	switch k {
	case 0:
		d.Conditions = append(d.Conditions, d.Conditions[last])
	case 1:
		d.Conditions[last].Expr = twoValued
	case 2:
		np := &d.Policies[r.IntN(len(d.Policies))]
		np.When = Node{Any: []Node{np.When, twoValued}}
	}
	return c
}

// csEdit makes one random edit of the kind an admin makes. It replaces nodes
// and never changes one in place, so the original is untouched.
func csEdit(r *rand.Rand, p *Prepared, units, groups []uuid.UUID) {
	d := &p.Document
	if len(d.Policies) == 0 {
		return
	}
	i := r.IntN(len(d.Policies))
	np := &d.Policies[i]
	extra := utSprinkleUnder(r, ptRandomNode(r, 2, 0), units)
	switch r.IntN(14) {
	case 0: // a conjunct added
		np.When = Node{All: []Node{np.When, extra}}
	case 1: // an alternative added
		np.When = Node{Any: []Node{np.When, extra}}
	case 2: // a conjunct or an alternative dropped
		k := func(ns []Node) []Node { j := r.IntN(len(ns)); return slices.Delete(slices.Clone(ns), j, j+1) }
		if len(np.When.All) > 1 {
			np.When = Node{All: k(np.When.All)}
		} else if len(np.When.Any) > 1 {
			np.When = Node{Any: k(np.When.Any)}
		}
	case 3: // negated
		w := np.When
		np.When = Node{Not: &w}
	case 4: // a policy dropped
		d.Policies = slices.Delete(d.Policies, i, i+1)
	case 5: // a policy renamed, at the end
		q := *np
		q.Name = "renamed"
		d.Policies = append(slices.Delete(d.Policies, i, i+1), q)
	case 6: // an op added or dropped
		if slices.Equal(np.Ops, []string{OpRead, OpWrite}) {
			np.Ops = []string{OpRead}
		} else if slices.Equal(np.Ops, []string{OpRead}) {
			np.Ops = []string{OpRead, OpInternal}
		}
	case 7: // to or fields changed
		if np.To != nil {
			np.To = [][]string{{"open"}, {"closed", "new"}, {"closed", "open"}}[r.IntN(3)]
		} else if slices.Equal(np.Ops, []string{OpWrite}) {
			np.Fields = [][]string{nil, {"a"}, {"b"}, {"b", "a"}}[r.IntN(4)]
		}
	case 8: // a condition edited behind its refs
		c := &d.Conditions[len(d.Conditions)-1]
		c.Expr = Node{Cmp: &Cond{Column: "state", Op: CondIn, Values: [][]string{{"open"}, {"closed", "open"}, {"new"}}[r.IntN(3)]}}
	case 9, 10: // the subject set of an all changed
		if len(np.When.All) > 1 && np.When.All[0].MemberOf != nil {
			ks := slices.Clone(np.When.All)
			j := r.IntN(len(groups))
			ks[0] = Node{MemberOf: &MemberOf{Groups: groups[j : j+1]}}
			np.When = Node{All: ks}
		}
	case 11:
		p.MaskList = append(p.MaskList, csMask(r))
	case 12:
		if len(p.MaskList) > 0 {
			p.MaskList = p.MaskList[1:]
		}
	case 13:
		if len(p.MaskList) > 0 {
			p.MaskList[0] = csMask(r)
		}
	}
}
