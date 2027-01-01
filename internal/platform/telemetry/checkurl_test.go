package telemetry_test

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"net/url"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/platform/telemetry"
)

func TestCheckPublicURL(t *testing.T) {
	t.Parallel()
	answers := map[string][]netip.Addr{
		"public.example.com":  {netip.MustParseAddr("203.0.113.10")},
		"private.example.com": {netip.MustParseAddr("10.0.0.5")},
		"mixed.example.com":   {netip.MustParseAddr("203.0.113.10"), netip.MustParseAddr("169.254.169.254")},
		"empty.example.com":   {},
	}
	opts := telemetry.WithEgressHooksForTest(telemetry.OutboundOptions{},
		func(_ context.Context, _, host string) ([]netip.Addr, error) {
			if a, ok := answers[host]; ok {
				return a, nil
			}
			return nil, &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
		},
		func(context.Context, string, string) (net.Conn, error) {
			t.Error("the check connected")
			return nil, errors.New("no")
		})
	for raw, ok := range map[string]bool{
		"https://public.example.com/v1":      true,
		"https://public.example.com:8443/v1": true,
		"https://203.0.113.10/v1":            true,
		"https://public.example.com:5432/v1": false,
		"https://public.example.com:x/v1":    false,
		"http://public.example.com/v1":       false,
		"https:///v1":                        false,
		"https://private.example.com/v1":     false,
		"https://mixed.example.com/v1":       false,
		"https://empty.example.com/v1":       false,
		"https://missing.example.com/v1":     false,
		"https://10.0.0.5/v1":                false,
		"https://169.254.169.254/latest":     false,
		"https://[::1]/v1":                   false,
		"https://[::ffff:10.0.0.5]/v1":       false,
	} {
		u, err := url.Parse(raw)
		if err != nil {
			if ok {
				t.Errorf("%s: %v", raw, err)
			}
			continue
		}
		err = telemetry.CheckPublicURLForTest(t.Context(), opts, u)
		if ok && err != nil || !ok && !errors.Is(err, telemetry.ErrEgressRefused) {
			t.Errorf("%s: error = %v, want allowed %v", raw, err, ok)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	u := &url.URL{Scheme: "https", Host: "missing.example.com"}
	if err := telemetry.CheckPublicURLForTest(ctx, opts, u); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: error = %v, want context.Canceled", err)
	}
}
