package certs

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Files in the folder of a CA.
const (
	CAFile     = "ca.pem"
	CAKeyFile  = "ca.key.enc"
	IssuedFile = "issued.log"
)

// Issuer does the work of nava-certs.
type Issuer struct {
	Now     func() time.Time
	OpenLog func(path string) (LogFile, error) // OpenLog, except in tests
	Out     io.Writer                          // what the operator reads
	derive  deriveKey
}

// NewIssuer returns an Issuer with the real clock and log.
func NewIssuer(out io.Writer) *Issuer {
	return &Issuer{Now: time.Now, OpenLog: OpenLog, Out: out, derive: pbkdf2Key}
}

func (i *Issuer) now() time.Time { return i.Now().UTC().Truncate(time.Second) }

// CARequest describes a new certificate authority.
type CARequest struct {
	Kind        Kind
	Environment string
	Pod         string
	Holders     []string // the people who keep the key; two outside dev and ci
	Dir         string
	Passphrase  string
}

// NewCA writes ca.pem, ca.key.enc and the first line of issued.log.
func (i *Issuer) NewCA(r CARequest) error {
	s, err := newScope(r.Kind, r.Environment, r.Pod)
	if err != nil {
		return err
	}
	holders, err := checkHolders(r.Holders, s.needsHolders())
	if err != nil {
		return err
	}
	if err := checkPassphrase(r.Passphrase); err != nil {
		return err
	}
	now := i.now()
	ca, err := newAuthority(s, now)
	if err != nil {
		return err
	}
	encrypted, err := encryptKey(i.derive, ca.key, r.Passphrase)
	if err != nil {
		return err
	}
	line, err := logLine(authorityLine{Time: now, Serial: serialText(ca.cert.SerialNumber),
		Authority: s.subject(), Expires: ca.cert.NotAfter, Holders: holders})
	if err != nil {
		return err
	}
	if err := writeNew(r.Dir, []file{
		certificateFile(CAFile, ca.cert),
		{name: CAKeyFile, data: encrypted, mode: secretMode},
		{name: IssuedFile, data: line, mode: secretMode},
	}); err != nil {
		return err
	}
	return i.print(describe(ca.cert))
}

func checkHolders(names []string, needed bool) ([]string, error) {
	holders := make([]string, 0, len(names))
	for _, name := range names {
		name = strings.Join(strings.Fields(name), " ")
		if name == "" {
			return nil, errors.New("a holder has an empty name")
		}
		if slices.ContainsFunc(holders, func(h string) bool { return strings.EqualFold(h, name) }) {
			return nil, errors.New("the holders must be different people")
		}
		holders = append(holders, name)
	}
	if needed && len(holders) != 2 {
		return nil, errors.New("outside dev and ci, two different holders must keep the CA key")
	}
	return holders, nil
}

// Request writes <name>.key and <name>.csr. The key stays where it is made.
func (i *Issuer) Request(name, dir string) error {
	if !knownName(name) {
		return unknownName(name)
	}
	key, err := newKey()
	if err != nil {
		return err
	}
	fingerprint, err := keyFingerprint(&key.PublicKey)
	if err != nil {
		return err
	}
	tmpl := &x509.CertificateRequest{Subject: pkix.Name{CommonName: name}}
	if _, server := serverScope(name); server {
		tmpl.DNSNames = []string{name}
	}
	der, err := x509.CreateCertificateRequest(rand.Reader, tmpl, key)
	if err != nil {
		return fmt.Errorf("create request: %w", err)
	}
	private, err := keyFile(name+".key", key)
	if err != nil {
		return err
	}
	request := file{name: name + ".csr", mode: publicMode,
		data: pem.EncodeToMemory(&pem.Block{Type: requestType, Bytes: der})}
	if err := writeNew(dir, []file{private, request}); err != nil {
		return err
	}
	return i.print(fmt.Sprintf("request: %s\nkey SHA-256: %s\n", name, fingerprint))
}

func unknownName(name string) error {
	return fmt.Errorf("%q is neither <server>.<pod>.<environment>.internal nor one of Temporal's names", name)
}

// SignRequest describes one certificate to sign.
type SignRequest struct {
	CADir      string
	CSRFile    string
	OutFile    string
	By         string // who signs, for issued.log
	Confirm    string // the name that the operator expects in the request
	Passphrase string
}

// Sign signs a request. It takes only the common name and the public key from
// it, and writes the line in issued.log before it signs.
func (i *Issuer) Sign(r SignRequest) error {
	name, pub, err := readRequest(r.CSRFile)
	if err != nil {
		return err
	}
	caCert, s, err := readAuthority(filepath.Join(r.CADir, CAFile))
	if err != nil {
		return err
	}
	fingerprint, err := keyFingerprint(pub)
	if err != nil {
		return err
	}
	if err := i.print(fmt.Sprintf("request: %s\nkey SHA-256: %s\nauthority: %s\n", name, fingerprint, s.subject())); err != nil {
		return err
	}
	if r.Confirm != name {
		return fmt.Errorf("the request is for %q, not for the confirmed name", name)
	}
	by := strings.TrimSpace(r.By)
	if by == "" {
		return errors.New("the name of the person who signs is missing")
	}
	now := i.now()
	tmpl, err := leafTemplate(s, name, now)
	if err != nil {
		return err
	}
	if tmpl.NotAfter.After(caCert.NotAfter) {
		return fmt.Errorf("the certificate would outlive its CA, which expires on %s: create a new CA", caCert.NotAfter.Format(time.DateOnly))
	}
	logPath := filepath.Join(r.CADir, IssuedFile)
	if err := checkLog(logPath, serialText(caCert.SerialNumber)); err != nil {
		return fmt.Errorf("nothing was signed, because %s can't be used: %w", IssuedFile, err)
	}
	if err := checkPassphrase(r.Passphrase); err != nil {
		return err
	}
	ca, err := i.openAuthority(r.CADir, caCert, s, r.Passphrase)
	if err != nil {
		return err
	}

	// Reserving the output first means that a bad path is found before the
	// log says that a certificate was signed.
	out, err := createNew(r.OutFile, publicMode)
	if err != nil {
		return err
	}
	line := issuedLine{Time: now, Serial: serialText(tmpl.SerialNumber), Name: name, Expires: tmpl.NotAfter, By: by}
	if err := appendLine(i.OpenLog, logPath, line); err != nil {
		out.discard()
		return fmt.Errorf("nothing was signed, because %s can't be written: %w", IssuedFile, err)
	}
	cert, err := ca.sign(tmpl, pub)
	if err != nil {
		out.discard()
		return err
	}
	if err := out.finish(certificateFile("", cert).data); err != nil {
		out.discard()
		return err
	}
	return i.print(describe(cert))
}

// leafTemplate is the whole content of a certificate except its key. Every
// name and usage comes from here, never from the request.
func leafTemplate(s scope, name string, now time.Time) (*x509.Certificate, error) {
	serial, err := newSerial()
	if err != nil {
		return nil, err
	}
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: name},
		NotBefore:    now.Add(-clockSkew),
		NotAfter:     now.Add(leafLifetime),
		KeyUsage:     x509.KeyUsageDigitalSignature,
	}
	named, isServer := serverScope(name)
	switch {
	case s.kind == KindServer && isServer && named == s:
		tmpl.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}
		tmpl.DNSNames = []string{name}
	case s.kind == KindTemporalClient && slices.Contains(temporalClients(), name):
		tmpl.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}
	case s.kind == KindTemporalClient && name == frontDoorName,
		s.kind == KindTemporalInternode && name == internodeName:
		tmpl.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth}
		tmpl.DNSNames = temporalServerNames()
		tmpl.IPAddresses = []net.IP{net.IPv4(127, 0, 0, 1)}
	default:
		return nil, fmt.Errorf("%q is not a name that %q may sign", name, s.subject())
	}
	return tmpl, nil
}

// readRequest returns the one name and the key of a signing request.
func readRequest(path string) (string, *ecdsa.PublicKey, error) {
	der, err := readPEM(path, requestType)
	if err != nil {
		return "", nil, err
	}
	csr, err := x509.ParseCertificateRequest(der)
	if err != nil {
		return "", nil, fmt.Errorf("read request: %w", err)
	}
	if err := csr.CheckSignature(); err != nil {
		return "", nil, fmt.Errorf("the request isn't signed with its own key: %w", err)
	}
	pub, ok := csr.PublicKey.(*ecdsa.PublicKey)
	if !ok || pub.Curve != elliptic.P256() {
		return "", nil, errors.New("the request's key must be ECDSA P-256")
	}
	name := csr.Subject.CommonName
	commonNames := 0
	for _, attribute := range csr.Subject.Names {
		if attribute.Type.Equal(asn1.ObjectIdentifier{2, 5, 4, 3}) {
			commonNames++
		}
	}
	if commonNames != 1 || len(csr.DNSNames) > 1 || len(csr.IPAddresses)+len(csr.EmailAddresses)+len(csr.URIs) > 0 {
		return "", nil, errors.New("the request must be for exactly one name, and not for an IP address, email address or URI")
	}
	if !knownName(name) {
		return "", nil, unknownName(name)
	}
	_, server := serverScope(name)
	if (server && len(csr.DNSNames) == 0) || (len(csr.DNSNames) == 1 && csr.DNSNames[0] != name) {
		return "", nil, fmt.Errorf("the request's DNS name differs from its common name %q", name)
	}
	return name, pub, nil
}

// readAuthority reads ca.pem. Its self-signature protects the subject, which
// says what this CA may sign.
func readAuthority(path string) (*x509.Certificate, scope, error) {
	der, err := readPEM(path, certificateType)
	if err != nil {
		return nil, scope{}, err
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, scope{}, fmt.Errorf("read CA certificate: %w", err)
	}
	if err := cert.CheckSignatureFrom(cert); err != nil {
		return nil, scope{}, fmt.Errorf("%s isn't a valid CA certificate: %w", path, err)
	}
	s, err := parseSubject(cert.Subject.CommonName)
	return cert, s, err
}

func (i *Issuer) openAuthority(dir string, cert *x509.Certificate, s scope, passphrase string) (*authority, error) {
	encrypted, err := os.ReadFile(filepath.Join(dir, CAKeyFile)) //nolint:gosec // G304: the CA folder that the operator names
	if err != nil {
		return nil, err
	}
	key, err := decryptKey(i.derive, encrypted, passphrase)
	if err != nil {
		return nil, err
	}
	if !key.PublicKey.Equal(cert.PublicKey) {
		return nil, fmt.Errorf("%s and %s don't belong together", CAFile, CAKeyFile)
	}
	return &authority{scope: s, cert: cert, key: key}, nil
}

// Show prints the certificates in a file.
func (i *Issuer) Show(path string) error {
	data, err := os.ReadFile(path) //nolint:gosec // G304: the operator names the file to show
	if err != nil {
		return err
	}
	var texts []string
	for block, rest := pem.Decode(data); block != nil; block, rest = pem.Decode(rest) {
		if block.Type != certificateType {
			continue
		}
		cert, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return fmt.Errorf("read certificate: %w", err)
		}
		texts = append(texts, describe(cert))
	}
	if len(texts) == 0 {
		return fmt.Errorf("%s holds no %s", path, certificateType)
	}
	return i.print(strings.Join(texts, "\n"))
}

func (i *Issuer) print(text string) error {
	_, err := io.WriteString(i.Out, text)
	return err
}

// describe quotes the names: a certificate from elsewhere may hold control
// characters that would change what the terminal shows.
func describe(cert *x509.Certificate) string {
	var b strings.Builder
	fmt.Fprintf(&b, "name:    %q\n", cert.Subject.CommonName)
	for _, n := range cert.DNSNames {
		fmt.Fprintf(&b, "DNS:     %q\n", n)
	}
	for _, ip := range cert.IPAddresses {
		fmt.Fprintf(&b, "IP:      %s\n", ip)
	}
	fmt.Fprintf(&b, "issuer:  %q\n", cert.Issuer.CommonName)
	fmt.Fprintf(&b, "serial:  %s\n", serialText(cert.SerialNumber))
	fmt.Fprintf(&b, "expires: %s\n", cert.NotAfter.UTC().Format(time.RFC3339))
	return b.String()
}

func serialText(serial *big.Int) string { return fmt.Sprintf("%032x", serial) }

func keyFingerprint(pub *ecdsa.PublicKey) (string, error) {
	der, err := x509.MarshalPKIXPublicKey(pub)
	if err != nil {
		return "", fmt.Errorf("encode public key: %w", err)
	}
	sum := sha256.Sum256(der)
	return hex.EncodeToString(sum[:]), nil
}
