package a2a_test

import (
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/a2a"
	"github.com/Navaladi2019/TicketingSystem/internal/ai/external"
)

// CI-8 (RFC-030) for the endpoint and the card: the shipped adapter reaches
// public addresses only. Rebinding is tested at the guard itself, in
// internal/platform/telemetry.
func TestPrivateAddressRefused(t *testing.T) {
	t.Parallel()
	tel, _ := newTelemetry(t)
	a, err := a2a.New(tel, a2a.Config{})
	if err != nil {
		t.Fatal(err)
	}
	for name, u := range map[string]string{
		"loopback": "https://127.0.0.1", "loopback v6": "https://[::1]", "mapped": "https://[::ffff:127.0.0.1]",
		"localhost": "https://localhost", "private 10": "https://10.1.2.3", "private 172": "https://172.16.0.1",
		"private 192": "https://192.168.1.1", "ula": "https://[fc00::1]", "link-local": "https://169.254.1.1",
		"link-local v6": "https://[fe80::1]", "metadata": "https://169.254.169.254", "metadata v6": "https://[fd00:ec2::254]",
		"plain http": "http://203.0.113.10", "port": "https://203.0.113.10:5432", "file": "file:///etc/passwd", "login": "https://u:p@203.0.113.10",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, _, err := a.FetchCard(t.Context(), u)
			wantCode(t, err, external.CodeEndpointRefused)
			for _, call := range calls(a, cardFor(u)) {
				_, err := call(t.Context())
				wantCode(t, err, external.CodeEndpointRefused)
			}
		})
	}
}
