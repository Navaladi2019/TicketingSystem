// Package openaicompat is the model.Provider adapter for servers that speak
// the OpenAI chat completions API (RFC-030 D16).
package openaicompat

import (
	"context"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/model"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/telemetry"
)

// Adapter implements model.Provider.
type Adapter struct{}

// New returns an Adapter.
func New(*telemetry.Telemetry) (*Adapter, error) { return &Adapter{}, nil }

// Chat implements model.Provider.
func (a *Adapter) Chat(context.Context, model.ChatRequest) (model.ChatResponse, error) {
	return model.ChatResponse{}, nil
}
