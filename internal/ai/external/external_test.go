package external_test

import (
	"context"
	"errors"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/external"
)

func TestErrorUnwrapsToItsKnownCause(t *testing.T) {
	t.Parallel()
	for code, want := range map[external.Code]error{
		external.CodeCanceled:          context.Canceled,
		external.CodeTimeout:           context.DeadlineExceeded,
		external.CodeLookupUnsupported: external.ErrLookupUnsupported,
		external.CodeUnavailable:       nil,
	} {
		err := external.NewError(code)
		if got := errors.Unwrap(err); !errors.Is(got, want) {
			t.Errorf("%s unwraps to %v, want %v", code, got, want)
		}
		if got, want := err.Error(), "external agent: "+string(code); got != want {
			t.Errorf("Error() = %q, want %q", got, want)
		}
	}
}

func TestTerminal(t *testing.T) {
	t.Parallel()
	for state, want := range map[external.State]bool{
		external.StateSubmitted: false, external.StateWorking: false,
		external.StateInputRequired: false, external.StateAuthRequired: false,
		external.StateCompleted: true, external.StateFailed: true,
		external.StateCanceled: true, external.StateRejected: true,
	} {
		if got := state.Terminal(); got != want {
			t.Errorf("%s.Terminal() = %v, want %v", state, got, want)
		}
	}
}
