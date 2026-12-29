package server

import (
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/audit"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
)

// No connector of this release has a text property, so no request reaches this
// answer yet. The catalogue's TestStore shows the error and its path.
func TestAdapterErrorNamesASecret(t *testing.T) {
	err := adapterError(fmt.Errorf("catalog: audit update: %w", &audit.ErrSecretInDiff{Path: "/config/note"}))
	pe, ok := errors.AsType[*problemError](err)
	if !ok || pe.code != problem.AdapterConfigInvalid || !slices.Equal(pe.fields, []problem.FieldError{{Pointer: "/config/note", Rule: "secret"}}) {
		t.Fatalf("got %#v, want 422 adapter_config_invalid at /config/note", err)
	}
}
