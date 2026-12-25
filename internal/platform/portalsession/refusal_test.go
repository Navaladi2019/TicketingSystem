package portalsession

import (
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/externalaccess"
)

// Each recheck alone refuses a session that otherwise holds (CI-X9).
func TestRefusal(t *testing.T) {
	t.Parallel()
	good := func() Session {
		return Session{
			Method: "email", EmailDomain: "customer.example", State: "active", TenantState: "active", AddressLive: true,
			PrincipalKind: "external", PrincipalEnabled: true,
			Settings: externalaccess.Settings{Enabled: true, Methods: externalaccess.Methods{Email: true}},
		}
	}
	if why := good().refusal(); why != "" {
		t.Fatalf("a good session is refused: %s", why)
	}
	seen := map[string]bool{}
	for name, off := range map[string]func(*Session){
		"tenant suspended":   func(s *Session) { s.TenantState = "suspended" },
		"tenant unset":       func(s *Session) { s.TenantState = "" },
		"address":            func(s *Session) { s.AddressLive = false },
		"access":             func(s *Session) { s.Settings.Enabled = false },
		"method":             func(s *Session) { s.Settings.Methods.Email = false },
		"another method":     func(s *Session) { s.Method = "guest" },
		"domain":             func(s *Session) { s.Settings.BlockedDomains = []string{"customer.example"} },
		"customer":           func(s *Session) { s.CustomerDisabled = true },
		"connection":         func(s *Session) { s.ConnectionDisabled = true },
		"company only":       func(s *Session) { s.CompanyOnly = true },
		"pending":            func(s *Session) { s.State = "pending" },
		"retired":            func(s *Session) { s.State = "retired" },
		"unused":             func(s *Session) { s.State = "unused" },
		"staff principal":    func(s *Session) { s.PrincipalKind = "user" },
		"principal disabled": func(s *Session) { s.PrincipalEnabled = false },
		"expired":            func(s *Session) { s.Expired = true },
		"idle":               func(s *Session) { s.Idle = true },
	} {
		s := good()
		off(&s)
		why := s.refusal()
		if why == "" {
			t.Errorf("%s: the session holds", name)
		}
		seen[why] = true
	}
	if len(seen) != 13 {
		t.Errorf("%d distinct reasons, want 13", len(seen))
	}
}
