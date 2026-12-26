package smtp

import (
	"context"
	"net"
)

// Test hooks on the unexported fields (export_test.go builds with this
// package's tests only).

// SetDial replaces the TCP connection, so a test can run on a fake clock.
func SetDial(s *Sender, f func(ctx context.Context) (net.Conn, error)) {
	s.dial = func(ctx context.Context, _, _ string) (net.Conn, error) { return f(ctx) }
}

// SetLogin makes s sign in without TLS, which New refuses.
func SetLogin(s *Sender, username, password string) {
	s.cfg.Username, s.cfg.Password = username, password
}
