package condition

import (
	"slices"
	"strings"
)

// Limits of Problems.
const (
	// MaxProblems is the most problems a list keeps.
	MaxProblems = 100
	// MaxPointer is the longest pointer of a kept problem, in bytes.
	MaxPointer = 1024
)

// Problems collects the problems of one document, sorted by pointer and one
// for each pointer. It keeps the first MaxProblems in that order, so what it
// holds is small however many are added, and is the same in whatever order the
// pointers come. The zero value is an empty list.
type Problems struct {
	list []Problem // at most MaxProblems, sorted
}

// Add reports rule at pointer. The first rule at a pointer stays. A pointer
// longer than MaxPointer is cut to its nearest parent that is not; the rule is
// then RuleInvalid, as the parent may well be there and known.
func (p *Problems) Add(pointer, rule string) {
	if len(pointer) > MaxPointer {
		// Cloned, or the list would keep the long one in memory.
		pointer = strings.Clone(pointer[:strings.LastIndexByte(pointer[:MaxPointer+1], '/')])
		rule = RuleInvalid
	}
	i, found := slices.BinarySearchFunc(p.list, pointer, func(a Problem, b string) int { return strings.Compare(a.Pointer, b) })
	if found || i == MaxProblems {
		return
	}
	if len(p.list) == MaxProblems {
		p.list = p.list[:MaxProblems-1]
	}
	p.list = slices.Insert(p.list, i, Problem{Pointer: pointer, Rule: rule})
}

// List returns the problems, nil when there are none.
func (p *Problems) List() []Problem { return p.list }
