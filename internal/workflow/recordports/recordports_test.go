package recordports

import (
	"errors"
	"fmt"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/audit/jsondiff"
	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/outbox"
	"github.com/Navaladi2019/TicketingSystem/internal/records/pipeline"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/interp"
)

// mapError sends every refusal to its port error and leaves transient
// failures retryable.
func TestMapError(t *testing.T) {
	boom := errors.New("connection reset")
	for name, c := range map[string]struct {
		err  error
		want error // nil: returned as a plain error, not a port error
	}{
		"nil":             {nil, nil},
		"not found":       {pipeline.ErrNotFound, interp.ErrNotFound},
		"no record":       {errNoRecord, interp.ErrNotFound},
		"forbidden":       {authz.ErrForbidden, interp.ErrForbidden},
		"too deep":        {fmt.Errorf("x: %w", outbox.ErrCascadeTooDeep), interp.ErrLoopLimit},
		"run closed":      {workerguard.ErrRunClosed, interp.ErrRunClosed},
		"stale cause":     {workerguard.ErrStaleCause, interp.ErrStaleCause},
		"foreign cause":   {workerguard.ErrForeignCause, interp.ErrForbidden},
		"missing cause":   {workerguard.ErrCauseNotFound, interp.ErrForbidden},
		"transition":      {&pipeline.ErrIllegalTransition{}, interp.ErrIllegalTransition},
		"validation":      {&pipeline.ErrValidation{}, interp.ErrValidation},
		"diff too large":  {&pipeline.ErrAtVersion{Err: fmt.Errorf("x: %w", jsondiff.ErrTooLarge)}, interp.ErrValidation},
		"invalid command": {pipeline.ErrInvalidCommand, interp.ErrValidation},
		// ADR-013-A2 A2-5: a removed or foreign group is a fixed rejection.
		"group removed":         {pipeline.ErrAssignmentGroupRemoved, interp.ErrValidation},
		"group removed wrapped": {fmt.Errorf("x: %w", pipeline.ErrAssignmentGroupRemoved), interp.ErrValidation},
		// P6-13: a fixed rejection, never retried.
		"immutable field":    {&pipeline.ErrAtVersion{Err: &pipeline.ErrFieldImmutable{Fields: []string{"/branch"}}}, interp.ErrValidation},
		"version conflict":   {pipeline.ErrVersionConflict, nil},
		"retryable":          {pipeline.ErrRetryable, nil},
		"other database err": {boom, nil},
	} {
		t.Run(name, func(t *testing.T) {
			got := mapError(c.err)
			switch {
			case c.err == nil:
				if got != nil {
					t.Errorf("mapError(nil) = %v", got)
				}
			case c.want != nil:
				if !errors.Is(got, c.want) {
					t.Errorf("mapError = %v, want %v", got, c.want)
				}
			default:
				for _, port := range []error{interp.ErrNotFound, interp.ErrValidation, interp.ErrIllegalTransition, interp.ErrForbidden, interp.ErrLoopLimit, interp.ErrRunClosed} {
					if errors.Is(got, port) {
						t.Errorf("mapError = %v: a transient failure became the non-retryable %v", got, port)
					}
				}
			}
		})
	}
}

// ADR-024 D14's table: which errors on_rejected is for. Everything else,
// an error nobody named included, fails or retries as without on_rejected.
func TestRefusedChange(t *testing.T) {
	at := func(err error) error { return &pipeline.ErrAtVersion{Err: err} }
	for name, c := range map[string]struct {
		err  error
		want bool
	}{
		"validation":            {at(&pipeline.ErrValidation{}), true},
		"immutable field":       {at(&pipeline.ErrFieldImmutable{Fields: []string{"/branch"}}), true},
		"unique value":          {at(&pipeline.ErrUniqueViolation{Field: "code"}), true},
		"group removed":         {at(pipeline.ErrAssignmentGroupRemoved), true},
		"illegal transition":    {at(&pipeline.ErrIllegalTransition{}), true},
		"loop limit":            {fmt.Errorf("x: %w", outbox.ErrCascadeTooDeep), false},
		"forbidden":             {authz.ErrForbidden, false},
		"field not writable":    {at(&authz.ErrFieldNotWritable{}), false},
		"run closed":            {workerguard.ErrRunClosed, false},
		"stale cause":           {workerguard.ErrStaleCause, false},
		"not found":             {pipeline.ErrNotFound, false},
		"no record":             {errNoRecord, false},
		"invalid command":       {fmt.Errorf("%w: x", pipeline.ErrInvalidCommand), false},
		"idempotency conflict":  {at(&pipeline.ErrIdempotencyConflict{}), false},
		"concurrent duplicate":  {at(&pipeline.ErrIdempotencyConflict{Concurrent: true}), false},
		"version conflict":      {at(pipeline.ErrVersionConflict), false},
		"deadlock":              {fmt.Errorf("%w: x", pipeline.ErrRetryable), false},
		"an error nobody named": {errors.New("connection reset"), false},
	} {
		t.Run(name, func(t *testing.T) {
			if got := refusedChange(c.err); got != c.want {
				t.Errorf("refusedChange(%v) = %t, want %t", c.err, got, c.want)
			}
		})
	}
}
