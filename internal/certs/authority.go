package certs

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"fmt"
	"math/big"
	"net"
	"time"
)

// Lifetimes (ADR-027 D3). Both count from the moment of issue; every
// certificate is also valid for the hour before it, for clocks that are behind.
const (
	caYears      = 5
	leafLifetime = 397 * 24 * time.Hour
	clockSkew    = time.Hour
)

// authority is a CA certificate with its private key.
type authority struct {
	scope scope
	cert  *x509.Certificate
	key   *ecdsa.PrivateKey
}

func newAuthority(s scope, now time.Time) (*authority, error) {
	key, err := newKey()
	if err != nil {
		return nil, err
	}
	serial, err := newSerial()
	if err != nil {
		return nil, err
	}
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: s.subject()},
		NotBefore:    now.Add(-clockSkew),
		NotAfter:     now.AddDate(caYears, 0, 0),
		KeyUsage:     x509.KeyUsageCertSign,
		// Path length 0: this CA signs leaves only, never an intermediate.
		IsCA: true, BasicConstraintsValid: true, MaxPathLen: 0, MaxPathLenZero: true,
	}
	if s.kind != KindServer {
		tmpl.KeyUsage |= x509.KeyUsageDigitalSignature // as in devcerts
	} else {
		// Verifiers apply a CA's extended key usage to everything below it, so
		// even a stolen CA key can't make a client certificate that works.
		tmpl.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}
		// Only this pod's names. A kind of name without a limit is allowed, so
		// addresses are excluded, and email and URI get a domain nobody has.
		tmpl.PermittedDNSDomainsCritical = true
		tmpl.PermittedDNSDomains = []string{s.domain()}
		tmpl.PermittedEmailAddresses = []string{"invalid"}
		tmpl.PermittedURIDomains = []string{"invalid"}
		tmpl.ExcludedIPRanges = []*net.IPNet{
			{IP: net.IPv4zero.To4(), Mask: net.CIDRMask(0, 32)},
			{IP: net.IPv6zero, Mask: net.CIDRMask(0, 128)},
		}
	}
	cert, err := createCertificate(tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return nil, err
	}
	return &authority{scope: s, cert: cert, key: key}, nil
}

// sign signs a leaf and checks the result as a client would, so a certificate
// that the CA's own limits forbid is never handed out.
func (a *authority) sign(tmpl *x509.Certificate, pub *ecdsa.PublicKey) (*x509.Certificate, error) {
	cert, err := createCertificate(tmpl, a.cert, pub, a.key)
	if err != nil {
		return nil, err
	}
	roots := x509.NewCertPool()
	roots.AddCert(a.cert)
	if _, err := cert.Verify(x509.VerifyOptions{
		Roots: roots, CurrentTime: tmpl.NotBefore.Add(clockSkew), KeyUsages: tmpl.ExtKeyUsage,
	}); err != nil {
		return nil, fmt.Errorf("the CA's own limits forbid this certificate: %w", err)
	}
	return cert, nil
}

func newKey() (*ecdsa.PrivateKey, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("create key: %w", err)
	}
	return key, nil
}

// newSerial returns 128 random bits.
func newSerial() (*big.Int, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return nil, fmt.Errorf("create serial number: %w", err)
	}
	return new(big.Int).SetBytes(b), nil
}

func createCertificate(tmpl, parent *x509.Certificate, pub *ecdsa.PublicKey, signer *ecdsa.PrivateKey) (*x509.Certificate, error) {
	der, err := x509.CreateCertificate(rand.Reader, tmpl, parent, pub, signer)
	if err != nil {
		return nil, fmt.Errorf("sign certificate: %w", err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, fmt.Errorf("read back certificate: %w", err)
	}
	return cert, nil
}
