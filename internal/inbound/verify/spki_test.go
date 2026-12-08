package verify_test

import (
	"crypto/sha256"
	"crypto/x509"
	"encoding/pem"
	"os"
	"path/filepath"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/inbound/verify"
)

// loadCert reads a fixed test certificate. client_a.pem and client_b.pem
// carry the same subject (CN=inbound-test-client) and different keys.
func loadCert(t *testing.T, name string) *x509.Certificate {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	block, _ := pem.Decode(raw)
	if block == nil {
		t.Fatalf("%s: no PEM block", name)
	}
	c, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestVerifySPKIPin(t *testing.T) {
	a := loadCert(t, "client_a.pem")
	b := loadCert(t, "client_b.pem")
	if a.Subject.String() != b.Subject.String() {
		t.Fatalf("fixtures must share a subject: %q vs %q", a.Subject, b.Subject)
	}
	pinA := sha256.Sum256(a.RawSubjectPublicKeyInfo)
	pinB := sha256.Sum256(b.RawSubjectPublicKeyInfo)

	if err := verify.VerifySPKIPin(a, [][32]byte{pinA}); err != nil {
		t.Fatalf("matching pin rejected: %v", err)
	}
	if err := verify.VerifySPKIPin(a, [][32]byte{pinB, pinA}); err != nil {
		t.Fatalf("second of two pins rejected: %v", err)
	}
	if err := verify.VerifySPKIPin(a, [][32]byte{pinA, pinB}); err != nil {
		t.Fatalf("first of two pins rejected: %v", err)
	}
	// Same subject, different key: the pin is on the key, not the name.
	requireUnauthenticated(t, verify.VerifySPKIPin(b, [][32]byte{pinA}))
	requireUnauthenticated(t, verify.VerifySPKIPin(nil, [][32]byte{pinA}))
	requireUnauthenticated(t, verify.VerifySPKIPin(a, nil))
	requireUnauthenticated(t, verify.VerifySPKIPin(&x509.Certificate{}, [][32]byte{sha256.Sum256(nil)}))
}

func TestVerifySPKIPinMoreThanTwoPinsPanics(t *testing.T) {
	a := loadCert(t, "client_a.pem")
	pin := sha256.Sum256(a.RawSubjectPublicKeyInfo)
	defer func() {
		if recover() == nil {
			t.Fatal("want panic for three pins")
		}
	}()
	_ = verify.VerifySPKIPin(a, [][32]byte{pin, pin, pin})
}
