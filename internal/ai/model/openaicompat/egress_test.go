package openaicompat_test

import (
	"context"
	"encoding/binary"
	"errors"
	"net"
	"net/netip"
	"sync/atomic"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/model"
)

// CI-8 (RFC-030) for model URLs: a tenant's URL reaches public addresses only.
func TestTenantURLRefused(t *testing.T) {
	t.Parallel()
	a, _ := adapter(t)
	for name, u := range map[string]string{
		"loopback": "https://127.0.0.1/v1", "loopback v6": "https://[::1]/v1", "mapped": "https://[::ffff:127.0.0.1]/v1",
		"private 10": "https://10.1.2.3/v1", "private 172": "https://172.16.0.1/v1", "private 192": "https://192.168.1.1/v1",
		"ula": "https://[fc00::1]/v1", "link-local": "https://169.254.1.1/v1", "link-local v6": "https://[fe80::1]/v1",
		"metadata": "https://169.254.169.254/latest", "metadata v6": "https://[fd00:ec2::254]/latest",
		"plain http": "http://203.0.113.10/v1", "port": "https://203.0.113.10:5432/v1",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, err := a.Chat(t.Context(), request(model.OriginTenant, u))
			wantCode(t, err, model.CodeBadRequest)
			if !errors.Is(err, model.ErrEndpointRefused) {
				t.Errorf("error = %v, want ErrEndpointRefused", err)
			}
		})
	}
}

// A host that is public when its URL is saved and private when it is called
// is refused. Not parallel: it replaces net.DefaultResolver, which the egress
// guard uses, with one that asks a DNS server of its own.
func TestTenantURLRebindingRefused(t *testing.T) {
	var answer atomic.Pointer[netip.Addr]
	set := func(s string) { ip := netip.MustParseAddr(s); answer.Store(&ip) }
	addr := serveDNS(t, &answer)
	orig := net.DefaultResolver
	t.Cleanup(func() { net.DefaultResolver = orig })
	net.DefaultResolver = &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "udp", addr)
	}}
	a, _ := adapter(t)

	set("203.0.113.10")
	got, err := net.DefaultResolver.LookupNetIP(t.Context(), "ip4", "rebind.example.com")
	if err != nil || len(got) != 1 || got[0].Unmap() != *answer.Load() {
		t.Fatalf("lookup when saved = %v, %v", got, err)
	}
	for _, ip := range []string{"127.0.0.1", "10.0.0.7", "169.254.169.254"} {
		set(ip)
		_, err = a.Chat(t.Context(), request(model.OriginTenant, "https://rebind.example.com/v1"))
		wantCode(t, err, model.CodeBadRequest)
		if !errors.Is(err, model.ErrEndpointRefused) {
			t.Errorf("rebound to %s: error = %v, want ErrEndpointRefused", ip, err)
		}
	}
}

// serveDNS answers every A question with the current answer and every other
// question with no records.
func serveDNS(t *testing.T, answer *atomic.Pointer[netip.Addr]) string {
	t.Helper()
	pc, err := (&net.ListenConfig{}).ListenPacket(t.Context(), "udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pc.Close() })
	go func() {
		buf := make([]byte, 1500)
		for {
			n, from, err := pc.ReadFrom(buf)
			if err != nil {
				return
			}
			end := 12
			for end < n && buf[end] != 0 {
				end += int(buf[end]) + 1
			}
			end += 5 // the root label, type and class
			if end > n {
				continue
			}
			reply := append([]byte{}, buf[:end]...)
			copy(reply[2:12], []byte{0x81, 0x80, 0, 1, 0, 0, 0, 0, 0, 0})
			if binary.BigEndian.Uint16(buf[end-4:]) == 1 {
				reply[7] = 1
				reply = append(reply, 0xc0, 12, 0, 1, 0, 1, 0, 0, 0, 0, 0, 4)
				reply = append(reply, answer.Load().AsSlice()...)
			}
			_, _ = pc.WriteTo(reply, from)
		}
	}()
	return pc.LocalAddr().String()
}
