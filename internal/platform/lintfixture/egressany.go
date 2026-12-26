//go:build lintfixture

package lintfixture

import "github.com/Navaladi2019/TicketingSystem/internal/platform/telemetry"

// AnyAddress builds a client that may reach loopback, private space and cloud
// metadata, outside the allow list. forbidigo must reject it (AR-033).
func AnyAddress(tel *telemetry.Telemetry) (*telemetry.OutboundClient, error) {
	return telemetry.NewOutboundClient(tel, telemetry.EgressAny, telemetry.OutboundOptions{})
}

// AnyAddressByNumber states EgressAny by its value instead of its name.
// forbidigo must reject the conversion (AR-033).
func AnyAddressByNumber(tel *telemetry.Telemetry) (*telemetry.OutboundClient, error) {
	return telemetry.NewOutboundClient(tel, telemetry.Egress(1), telemetry.OutboundOptions{})
}
