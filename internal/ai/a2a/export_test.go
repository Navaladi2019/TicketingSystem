package a2a

import "github.com/Navaladi2019/TicketingSystem/internal/platform/telemetry"

// NewForTest is New with an outbound client of the test's choice, so that a
// test server on loopback can be reached.
func NewForTest(out *telemetry.OutboundClient, cfg Config) (*Adapter, error) {
	return newAdapter(out, cfg)
}
