package pipeline

import (
	"context"
	"maps"
	"slices"

	"github.com/Navaladi2019/TicketingSystem/internal/jsonnum"
	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
	"github.com/Navaladi2019/TicketingSystem/internal/records/store"
)

// codeNumbersTooLong is the validation code of a write whose numbers take too
// many characters written out.
const codeNumbersTooLong = "numbers_too_long"

// numbersOf is what checkNumbers counts: what the caller sent, and the record's
// data and dormant_data before the write and after it, without new defaults.
// before is nil on a create, and dormant_data unless the category changes.
type numbersOf struct {
	sent, before, after     map[string]any
	asideBefore, asideAfter store.Dormant
}

// checkNumbers refuses a write that leaves the numbers of data, or of
// dormant_data, longer than jsonnum.MaxWrittenLength written out and longer
// than they were (TICK-1967): the server writes them out in every answer.
//
// The refusal must not tell the length of a stored number that the caller may
// not read. So the caller's hidden fields count only with what the caller sent
// in them, and only after the write.
//
// A write without a user's permissions has no caller to hide fields from, but
// a user may see whether it was saved. So it is refused for what it sends
// alone, never for what is stored.
func (w *write) checkNumbers(ctx context.Context, n numbersOf) error {
	if w.cmd.Source.system() {
		if lengthOf(n.sent, nil) <= jsonnum.MaxWrittenLength {
			return nil
		}
		return numbersTooLong(w.longestOf(n.sent))
	}
	// The full count is never less than the caller's, and needs no policy.
	if lengthOf(n.after, nil) <= jsonnum.MaxWrittenLength && asideLength(n.asideAfter, nil) <= jsonnum.MaxWrittenLength {
		return nil
	}
	hidden, err := w.hiddenFrom(ctx, n)
	if err != nil {
		return err
	}
	after := lengthOf(n.after, hidden)
	for f := range hidden {
		after += jsonnum.WrittenLengthOf(n.sent[f])
	}
	if !tooLong(lengthOf(n.before, hidden), after) && !tooLong(asideLength(n.asideBefore, hidden), asideLength(n.asideAfter, hidden)) {
		return nil
	}
	return numbersTooLong(w.longestSent(n, hidden))
}

func numbersTooLong(field string) error {
	return &ErrValidation{Fields: []metadata.FieldError{{Path: "/" + escape(field), Code: codeNumbersTooLong}}}
}

func tooLong(before, after int) bool {
	return after > jsonnum.MaxWrittenLength && after > before
}

// longestSent is the field with the longest numbers after the write, of those
// the caller sent.
func (w *write) longestSent(n numbersOf, hidden map[string]bool) string {
	values := make(map[string]any, len(n.sent))
	for f, v := range n.sent {
		if !hidden[f] { // of a hidden field never the merged value
			v = n.after[f]
		}
		values[f] = v
	}
	return w.longestOf(values)
}

// longestOf is the field of values with the longest numbers, the first by name
// of equal ones. When none has a number, only a change of category can have
// made the record longer, so it is the category field.
func (w *write) longestOf(values map[string]any) string {
	field, longest := w.def.Selector(), 0
	for _, f := range slices.Sorted(maps.Keys(values)) {
		if length := jsonnum.WrittenLengthOf(values[f]); length > longest {
			field, longest = f, length
		}
	}
	return field
}

// hiddenFrom is the set of n's fields that the caller may not read: none on a
// create, where the caller sent every value.
func (w *write) hiddenFrom(ctx context.Context, n numbersOf) (map[string]bool, error) {
	if n.before == nil {
		return nil, nil //nolint:nilnil // nil is the empty set
	}
	fields := map[string]bool{}
	add := func(data map[string]any) {
		for f := range data {
			fields[f] = true
		}
	}
	add(n.sent)
	add(n.before)
	add(n.after)
	for _, aside := range []store.Dormant{n.asideBefore, n.asideAfter} {
		for _, data := range aside {
			add(data)
		}
	}
	names, err := w.unreadable(ctx, slices.Sorted(maps.Keys(fields)))
	if err != nil {
		return nil, err
	}
	hidden := make(map[string]bool, len(names))
	for _, f := range names {
		hidden[f] = true
	}
	return hidden, nil
}

// lengthOf is the length of the numbers in data's fields, without those in
// except.
func lengthOf(data map[string]any, except map[string]bool) int {
	sum := 0
	for f, v := range data {
		if !except[f] {
			sum += jsonnum.WrittenLengthOf(v)
		}
	}
	return sum
}

func asideLength(aside store.Dormant, except map[string]bool) int {
	sum := 0
	for _, data := range aside {
		sum += lengthOf(data, except)
	}
	return sum
}
