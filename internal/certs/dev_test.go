package certs

import (
	"crypto/tls"
	"os"
	"slices"
	"strings"
	"testing"
)

func TestDev(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	if err := b.Dev(b.dir, false); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(b.dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	// The exact list also shows that no CA key is left on disk.
	if want := []string{"keycloak.key", "keycloak.pem", "pgbouncer.key", "pgbouncer.pem", "pod1-server-ca.pem",
		"postgres.key", "postgres.pem", "shared-postgres.key", "shared-postgres.pem", "shared-server-ca.pem"}; !slices.Equal(names, want) {
		t.Errorf("files %q, want %q", names, want)
	}
	for file, server := range map[string]struct{ ca, name string }{
		"postgres":        {"pod1-server-ca.pem", "pg.pod1.dev.internal"},
		"pgbouncer":       {"pod1-server-ca.pem", "pgbouncer.pod1.dev.internal"},
		"keycloak":        {"shared-server-ca.pem", "keycloak.shared.dev.internal"},
		"shared-postgres": {"shared-server-ca.pem", "pg.shared.dev.internal"},
	} {
		pair, err := tls.LoadX509KeyPair(b.path(file+".pem"), b.path(file+".key"))
		if err != nil {
			t.Errorf("%s: %v", file, err)
			continue
		}
		ca := readCertificate(t, b.path(server.ca))
		if err := dialServer(t, pair, ca, server.name); err != nil {
			t.Errorf("%s: %v", file, err)
		}
	}
}

func TestDevReplacesFilesOnlyWithForce(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	writeFile(t, b.path("keycloak.key"), []byte("keep me"))
	if err := b.Dev(b.dir, false); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Errorf("error %v", err)
	}
	onlyFile(t, b.dir, "keycloak.key")
	for range 2 {
		if err := b.Dev(b.dir, true); err != nil {
			t.Fatal(err)
		}
	}
	if string(readFile(t, b.path("keycloak.key"))) == "keep me" {
		t.Error("--force kept the old file")
	}
}
