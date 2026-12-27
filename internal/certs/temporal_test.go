package certs

import (
	"crypto/x509"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"net"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const devcertsSource = "../../temporal-server/internal/devcerts/devcerts.go"

// devcerts is in another Go module and can't be imported, so this reads its
// source: the names must not drift apart.
func TestTemporalNamesMatchDevcerts(t *testing.T) {
	t.Parallel()
	source, err := parser.ParseFile(token.NewFileSet(), devcertsSource, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	found := map[string][]string{}
	for _, decl := range source.Decls {
		switch d := decl.(type) {
		case *ast.FuncDecl:
			if d.Name.Name == "PlatformCNs" {
				found[d.Name.Name] = stringsIn(t, d.Body)
			}
		case *ast.GenDecl:
			for _, spec := range d.Specs {
				if v, ok := spec.(*ast.ValueSpec); ok && v.Names[0].Name == "ServerNames" {
					found["ServerNames"] = stringsIn(t, v)
				}
			}
		}
	}
	if !slices.Equal(found["PlatformCNs"], temporalClients()) {
		t.Errorf("client names %q, devcerts has %q", temporalClients(), found["PlatformCNs"])
	}
	if !slices.Equal(found["ServerNames"], temporalServerNames()) {
		t.Errorf("server names %q, devcerts has %q", temporalServerNames(), found["ServerNames"])
	}
}

func stringsIn(t *testing.T, node ast.Node) []string {
	t.Helper()
	var found []string
	ast.Inspect(node, func(n ast.Node) bool {
		if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING {
			s, err := strconv.Unquote(lit.Value)
			if err != nil {
				t.Fatal(err)
			}
			found = append(found, s)
		}
		return true
	})
	return found
}

// The certificate profiles below are devcerts' own. This fails when devcerts
// changes one, and then the test after it must change too.
func TestTemporalProfilesMatchDevcerts(t *testing.T) {
	t.Parallel()
	fset := token.NewFileSet()
	source, err := parser.ParseFile(fset, devcertsSource, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	text := func(node any) string {
		var b strings.Builder
		if err := printer.Fprint(&b, fset, node); err != nil {
			t.Fatal(err)
		}
		return b.String()
	}
	got := map[string]string{}
	ast.Inspect(source, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.CaseClause:
			got[text(n.List[0])] = text(n.Body)
		case *ast.KeyValueExpr:
			if text(n.Key) == "KeyUsage" {
				got["every certificate"] = text(n.Value)
			}
		}
		return true
	})
	for name, want := range map[string]string{
		"every certificate": "x509.KeyUsageDigitalSignature",
		"kindCA": "tmpl.IsCA, tmpl.BasicConstraintsValid, tmpl.MaxPathLen, tmpl.MaxPathLenZero = true, true, 0, true\n" +
			"tmpl.KeyUsage |= x509.KeyUsageCertSign",
		"kindServer": "tmpl.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth}\n" +
			"tmpl.DNSNames = ServerNames\n" +
			`tmpl.IPAddresses = []net.IP{net.ParseIP("127.0.0.1")}`,
		"kindClient": "tmpl.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}",
	} {
		if got[name] != want {
			t.Errorf("%s: devcerts has\n%s\nwant\n%s", name, got[name], want)
		}
	}
}

func TestTemporalCertificates(t *testing.T) {
	t.Parallel()
	both := []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth}
	for kind, names := range map[Kind][]string{
		KindTemporalClient:    append(temporalClients(), "temporal"),
		KindTemporalInternode: {"temporal-internode"},
	} {
		b := newBench(t)
		b.newCA(t, kind)
		ca := readCertificate(t, b.path("ca/ca.pem"))
		if !ca.IsCA || ca.MaxPathLen != 0 || !ca.MaxPathLenZero || len(ca.ExtKeyUsage) != 0 ||
			ca.KeyUsage != x509.KeyUsageDigitalSignature|x509.KeyUsageCertSign {
			t.Errorf("%s: CA %v, path length %d %v, usages %v %v", kind, ca.IsCA, ca.MaxPathLen, ca.MaxPathLenZero, ca.KeyUsage, ca.ExtKeyUsage)
		}
		if ca.PermittedDNSDomains != nil || ca.ExcludedIPRanges != nil {
			t.Errorf("%s: the CA has a name constraint", kind)
		}
		for _, name := range names {
			r := b.signing(t, name)
			r.OutFile = b.path(name + ".pem")
			if err := b.Sign(r); err != nil {
				t.Errorf("%s: %v", name, err)
				continue
			}
			cert := readCertificate(t, r.OutFile)
			usages, dns, ips := both, []string{"localhost", "temporal", "temporal-server"}, []net.IP{net.IPv4(127, 0, 0, 1)}
			if slices.Contains(temporalClients(), name) {
				usages, dns, ips = both[1:], nil, nil
			}
			if cert.IsCA || cert.KeyUsage != x509.KeyUsageDigitalSignature || !slices.Equal(cert.ExtKeyUsage, usages) {
				t.Errorf("%s: CA %v, usages %v %v", name, cert.IsCA, cert.KeyUsage, cert.ExtKeyUsage)
			}
			if cert.Subject.String() != "CN="+name || !slices.Equal(cert.DNSNames, dns) || !slices.EqualFunc(cert.IPAddresses, ips, net.IP.Equal) {
				t.Errorf("%s: names %q %q %v", name, cert.Subject, cert.DNSNames, cert.IPAddresses)
			}
		}
	}
}

func TestTemporalNamesOutsideTheTableAreRefused(t *testing.T) {
	t.Parallel()
	for kind, names := range map[Kind][]string{
		KindTemporalClient:    {"temporal-internode", serverName, "nava-unknown"},
		KindTemporalInternode: {"temporal", "nava-core", serverName},
	} {
		b := newBench(t)
		b.newCA(t, kind)
		for _, name := range names {
			path := filepath.Join(t.TempDir(), "x.csr")
			tmpl := &x509.CertificateRequest{}
			tmpl.Subject.CommonName = name
			if name == serverName {
				tmpl.DNSNames = []string{name}
			}
			foreignRequest(t, path, tmpl, p256(t))
			b.refused(t, b.Sign(b.signRequest(name, path)), name)
		}
	}
}
