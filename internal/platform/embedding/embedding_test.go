package embedding_test

import (
	"context"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/platform/embedding"
)

func TestFromContextBareIsFalse(t *testing.T) {
	t.Parallel()
	c, ok := embedding.FromContext(t.Context())
	if ok || c != (embedding.Client{}) {
		t.Fatalf("bare context = %+v, %v; want zero, false", c, ok)
	}
}

func TestWithClientRoundTrip(t *testing.T) {
	t.Parallel()
	want := embedding.Client{ClientID: "host-x", Share: 0.5}
	got, ok := embedding.FromContext(embedding.WithClient(t.Context(), want))
	if !ok || got != want {
		t.Fatalf("FromContext = %+v, %v; want %+v, true", got, ok, want)
	}
}

// A Client stored under another key is not the request's client.
func TestFromContextIgnoresForeignKeys(t *testing.T) {
	t.Parallel()
	type otherKey struct{}
	ctx := context.WithValue(t.Context(), otherKey{}, embedding.Client{ClientID: "host-x"})
	if c, ok := embedding.FromContext(ctx); ok {
		t.Fatalf("foreign key read as %+v", c)
	}
}

// C1 pins the constant values the registry and gate store and compare.
func TestConstants(t *testing.T) {
	t.Parallel()
	got := [...]string{embedding.StateEnabled, embedding.StateDisabled, embedding.KindBrowser, embedding.KindIntegration}
	want := [...]string{"enabled", "disabled", "browser", "integration"}
	if got != want {
		t.Fatalf("constants = %v, want %v", got, want)
	}
}
