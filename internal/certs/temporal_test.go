package certs

import (
	"crypto/x509"
	"go/ast"
	"go/parser"
	"go/token"
	"net"
	"os"
	"os/exec"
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

// runDevcerts runs the real devcerts, copied into a module of its own, and
// returns the folder with its files.
func runDevcerts(t *testing.T) string {
	t.Helper()
	module, out := t.TempDir(), t.TempDir()
	source := strings.Replace(string(readFile(t, devcertsSource)), "package devcerts", "package main", 1)
	writeFile(t, filepath.Join(module, "devcerts.go"), []byte(source))
	writeFile(t, filepath.Join(module, "go.mod"), []byte("module devcertsrun\n\ngo 1.27\n"))
	writeFile(t, filepath.Join(module, "main.go"), []byte(`package main

import (
	"os"
	"time"
)

func main() {
	if err := WriteInstallation(os.Args[1], time.Hour); err != nil {
		panic(err)
	}
}
`))
	cmd := exec.CommandContext(t.Context(), "go", "run", ".", out)
	cmd.Dir = module
	cmd.Env = append(os.Environ(), "GOWORK=off", "GOFLAGS=")
	if text, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("devcerts: %v\n%s", err, text)
	}
	return out
}

func TestTemporalCertificatesMatchDevcertsFiles(t *testing.T) {
	t.Parallel()
	devcerts := runDevcerts(t)
	type leaf struct{ request, devFile string }
	clients := []leaf{{"temporal", "server.pem"}}
	for _, name := range temporalClients() {
		clients = append(clients, leaf{name, name + ".pem"})
	}
	for _, tc := range []struct {
		kind   Kind
		caFile string
		leaves []leaf
	}{
		{KindTemporalClient, "ca.pem", clients},
		{KindTemporalInternode, "internode-ca.pem", []leaf{{"temporal-internode", "internode.pem"}}},
	} {
		b := newBench(t)
		b.newCA(t, tc.kind)
		ca := readCertificate(t, b.path("ca/ca.pem"))
		sameProfile(t, ca, readCertificate(t, filepath.Join(devcerts, tc.caFile)))
		if ca.PermittedDNSDomains != nil || ca.ExcludedIPRanges != nil {
			t.Errorf("%s: the CA has a name constraint", tc.kind)
		}
		for _, l := range tc.leaves {
			r := b.signing(t, l.request)
			r.OutFile = b.path(l.devFile)
			if err := b.Sign(r); err != nil {
				t.Errorf("%s: %v", l.request, err)
				continue
			}
			cert, want := readCertificate(t, r.OutFile), readCertificate(t, filepath.Join(devcerts, l.devFile))
			if cert.Subject.CommonName != want.Subject.CommonName {
				t.Errorf("common name %q, devcerts has %q", cert.Subject.CommonName, want.Subject.CommonName)
			}
			sameProfile(t, cert, want)
		}
	}
}

func sameProfile(t *testing.T, got, want *x509.Certificate) {
	t.Helper()
	name := got.Subject.CommonName
	if !slices.Equal(got.DNSNames, want.DNSNames) || !slices.EqualFunc(got.IPAddresses, want.IPAddresses, net.IP.Equal) {
		t.Errorf("%s: names %q %v, devcerts has %q %v", name, got.DNSNames, got.IPAddresses, want.DNSNames, want.IPAddresses)
	}
	if got.KeyUsage != want.KeyUsage || !slices.Equal(got.ExtKeyUsage, want.ExtKeyUsage) {
		t.Errorf("%s: usages %v %v, devcerts has %v %v", name, got.KeyUsage, got.ExtKeyUsage, want.KeyUsage, want.ExtKeyUsage)
	}
	if got.IsCA != want.IsCA || got.MaxPathLen != want.MaxPathLen || got.MaxPathLenZero != want.MaxPathLenZero {
		t.Errorf("%s: CA %v, path length %d %v, devcerts has %v, %d %v", name,
			got.IsCA, got.MaxPathLen, got.MaxPathLenZero, want.IsCA, want.MaxPathLen, want.MaxPathLenZero)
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
