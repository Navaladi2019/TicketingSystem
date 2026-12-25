// Package a2a is the external.ExternalAgent adapter for agents that speak A2A
// 1.x over HTTP+JSON.
package a2a

import (
	"context"
	"net/http"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/external"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/telemetry"
)

// Config tunes an Adapter. The zero value is valid.
type Config struct {
	Credential   func(http.RoundTripper) http.RoundTripper
	MaxBodyBytes int64
}

// Adapter implements external.ExternalAgent.
type Adapter struct{}

// New returns an Adapter.
func New(*telemetry.Telemetry, Config) (*Adapter, error) { return &Adapter{}, nil }

func newAdapter(*telemetry.OutboundClient, Config) (*Adapter, error) { return &Adapter{}, nil }

func (*Adapter) FetchCard(context.Context, string) (*external.Card, [32]byte, error) {
	return &external.Card{}, [32]byte{}, nil
}
func (*Adapter) Start(context.Context, *external.Card, external.StartRequest) (external.Snapshot, error) {
	return external.Snapshot{}, nil
}
func (*Adapter) Continue(context.Context, *external.Card, external.ContinueRequest) (external.Snapshot, error) {
	return external.Snapshot{}, nil
}
func (*Adapter) Get(context.Context, *external.Card, string) (external.Snapshot, error) {
	return external.Snapshot{}, nil
}
func (*Adapter) FindByRunKey(context.Context, *external.Card, string) ([]external.Snapshot, error) {
	return nil, nil
}
func (*Adapter) Cancel(context.Context, *external.Card, string) (external.Snapshot, error) {
	return external.Snapshot{}, nil
}
