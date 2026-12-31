package pipeline

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
	"github.com/Navaladi2019/TicketingSystem/internal/records/store"
)

// Category fields on a write (ADR-015 D4, D5, D8). metadata.Validate already
// refuses another category's field; this file enforces what a category
// requires and moves values when a record changes category.

// changeCategory makes D5's moves in merged, the caller's write, when it
// changes the record's category, and returns the stored dormant_data and the
// one to store. next is nil when the category is the same: dormant_data is then
// neither read nor written.
func (w *write) changeCategory(ctx context.Context, rec *store.Record, before, merged, patch map[string]any) (stored, next store.Dormant, err error) {
	from, to := w.def.CategoryOf(before), w.def.CategoryOf(merged)
	if from == to {
		return nil, nil, nil
	}
	stored, err = store.ReadDormant(ctx, w.tx, w.tenant, rec.ID, rec.Version)
	if errors.Is(err, store.ErrStale) {
		return nil, nil, ErrVersionConflict
	}
	if err != nil {
		return nil, nil, fmt.Errorf("pipeline: %w", err)
	}
	next = maps.Clone(stored) // moveFields replaces its members, never changes one
	moveFields(w.def, from, to, merged, patch, next)
	return stored, next, nil
}

// moveFields moves a record's values from category from to category to. data
// is the payload with patch merged in; it and dormant are changed in place.
// A field the caller sent stays as sent: a value the new category lacks is
// Validate's to refuse, and null neither sets a value aside nor brings one
// back.
func moveFields(def *metadata.Compiled, from, to string, data, patch map[string]any, dormant store.Dormant) {
	enters := def.FieldsOf(to)
	left := map[string]any{}
	for _, f := range def.FieldsOf(from) {
		v, has := data[f]
		_, sent := patch[f]
		if has && !sent && !slices.Contains(enters, f) {
			left[f] = v
			delete(data, f)
		}
	}
	delete(dormant, from)
	if len(left) > 0 {
		dormant[from] = left
	}
	for _, f := range enters {
		v, aside := dormant[to][f]
		_, has := data[f]
		_, sent := patch[f]
		if aside && !has && !sent {
			data[f] = v
		}
	}
	delete(dormant, to)
}

// validate checks a payload about to be stored: against the schema, and for
// values that the data column can't hold.
func validate(def *metadata.Compiled, after map[string]any) []metadata.FieldError {
	return metadata.AddUnstorable(def.Validate(after), after)
}

// categoryErrors validates an update's after, with D4's and D8's errors.
// changed is whether the write changes the record's category.
func (w *write) categoryErrors(ctx context.Context, changed bool, before, after, patch map[string]any) ([]metadata.FieldError, error) {
	required := w.def.RequiredIn(w.def.CategoryOf(after))
	if changed {
		// D8: a required field the caller may not read and did not send is
		// missing, wherever its value is. Dropped before Validate, so no other
		// error can tell of the value either; the write is refused below.
		hidden, err := w.unreadable(ctx, required)
		if err != nil {
			return nil, err
		}
		for _, f := range hidden {
			if _, sent := patch[f]; !sent {
				delete(after, f)
			}
		}
		return entryErrors(w.def, after, validate(w.def, after)), nil
	}
	fe := validate(w.def, after)
	// A record that already lacks a required field may be edited (D4): only a
	// field this write removes is an error, and one the caller may not read
	// and sends as null, which must not tell whether it had a value (D8).
	var nulled []string
	for _, f := range required {
		if _, has := after[f]; has {
			continue
		}
		_, had := before[f]
		if had {
			fe = metadata.AddFieldError(fe, missing(f))
		} else if _, sent := patch[f]; sent {
			nulled = append(nulled, f)
		}
	}
	hidden, err := w.unreadable(ctx, nulled)
	if err != nil {
		return nil, err
	}
	for _, f := range hidden {
		fe = metadata.AddFieldError(fe, missing(f))
	}
	return fe, nil
}

// entryErrors adds to fe the errors of a record that enters its category: on
// a create and on a change. The category may not be retired (D6), and every
// field it requires must be there (D4).
func entryErrors(def *metadata.Compiled, after map[string]any, fe []metadata.FieldError) []metadata.FieldError {
	category := def.CategoryOf(after)
	if def.Retired(category) {
		fe = metadata.AddFieldError(fe, metadata.FieldError{Path: "/" + escape(def.Selector()), Code: "category_retired"})
	}
	for _, f := range def.RequiredIn(category) {
		if _, has := after[f]; !has {
			fe = metadata.AddFieldError(fe, missing(f))
		}
	}
	return fe
}

func missing(field string) metadata.FieldError {
	return metadata.FieldError{Path: "/" + escape(field), Code: "required"}
}

// unreadable returns those of fields the write's caller may not read. A
// system source has no caller.
func (w *write) unreadable(ctx context.Context, fields []string) ([]string, error) {
	if len(fields) == 0 || w.cmd.Source.system() {
		return nil, nil
	}
	hidden, err := w.p.authz.UnreadableFields(ctx, w.tx, w.cmd.Actor, w.cmd.EntityKey, fields)
	if err != nil && !errors.Is(err, authz.ErrForbidden) {
		return nil, fmt.Errorf("pipeline: %w", err)
	}
	return hidden, err
}
