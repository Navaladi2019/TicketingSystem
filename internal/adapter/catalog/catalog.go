// Package catalog lists every connector built into the platform. Nothing is
// loaded at run time (ADR-023 D15).
package catalog

import (
	"errors"
	"fmt"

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
	type id struct {
		key     string
		version int
	}
	var errs []error
	seen := map[id]bool{}
	for _, a := range webhooks {
		if err := webhook.Validate(a); err != nil {
			errs = append(errs, err)
		}
		d := a.Descriptor()
		k := id{d.Key, d.Version}
		if seen[k] {
			errs = append(errs, fmt.Errorf("connector %s version %d is listed twice", k.key, k.version))
		}
		seen[k] = true
	}
	return errors.Join(errs...)
}
