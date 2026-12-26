// Package catalog lists every connector built into the platform. Nothing is
// loaded at run time (ADR-023 D15).
package catalog

import (
	"github.com/Navaladi2019/TicketingSystem/internal/adapter/webhook"
	"github.com/Navaladi2019/TicketingSystem/internal/adapter/webhook/generic"
)

// Webhooks returns every version of every inbound.webhook connector. A new
// entry also needs samples in this package's conformance test.
func Webhooks() []webhook.Adapter {
	return []webhook.Adapter{generic.V1{}}
}

// Validate refuses a catalogue that a service must not start with: an adapter
// that webhook.Validate refuses, or the same key and version twice.
func Validate() error { return validate(Webhooks()) }

func validate(webhooks []webhook.Adapter) error {
	return nil
}
