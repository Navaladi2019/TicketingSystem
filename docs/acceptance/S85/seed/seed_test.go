package main

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/secret"
	"github.com/Navaladi2019/TicketingSystem/internal/secret/open"
)

// The scan is the kit's proof that no value leaks, so it must find each form.
func TestScanFindsAMarkerInEveryForm(t *testing.T) {
	value := markerFor(uuid.New(), secret.KindAIModelKey) + "abc"
	forms := map[string]string{
		"text":      value,
		"hex":       `\x` + hex.EncodeToString([]byte(value)),
		"upper hex": strings.ToUpper(hex.EncodeToString([]byte(value))),
		"base64":    base64.StdEncoding.EncodeToString([]byte(value)),
		"base64, 1": base64.StdEncoding.EncodeToString([]byte("x" + value)),
		"base64, 2": base64.StdEncoding.EncodeToString([]byte("xy" + value)),
		"raw url":   base64.RawURLEncoding.EncodeToString([]byte("xyz" + value)),
	}
	file := filepath.Join(t.TempDir(), "f")
	for name, form := range forms {
		if err := os.WriteFile(file, []byte("before "+form+" after\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := scan([]string{file}, io.Discard); err == nil {
			t.Errorf("%s: not found", name)
		}
	}
	if err := os.WriteFile(file, []byte("s85-marker is a word in the kit's own text\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := scan([]string{file}, io.Discard); err != nil {
		t.Errorf("a file without a value: %v", err)
	}
}

// A scan that read nothing must not pass.
func TestScanRefusesNothing(t *testing.T) {
	empty := filepath.Join(t.TempDir(), "empty")
	if err := os.WriteFile(empty, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, files := range [][]string{nil, {empty}, {empty + ".missing"}} {
		if err := scan(files, io.Discard); err == nil {
			t.Errorf("scan %q passed", files)
		}
	}
}

func TestCheckMarker(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	v, err := newMarker(a, secret.KindInboundHMAC)
	if err != nil {
		t.Fatal(err)
	}
	check := func(tenant uuid.UUID, kind secret.Kind) error {
		return v.Expose(func(p []byte) error { return checkMarker(p, tenant, kind) })
	}
	if err := check(a, secret.KindInboundHMAC); err != nil {
		t.Error(err)
	}
	for name, err := range map[string]error{"tenant": check(b, secret.KindInboundHMAC), "kind": check(a, secret.KindAIModelKey)} {
		if err == nil || strings.Contains(err.Error(), a.String()) {
			t.Errorf("another %s: %v, want an error without the value", name, err)
		}
	}
}

func TestUsage(t *testing.T) {
	id := uuid.NewString()
	for _, args := range [][]string{
		nil, {"nope", "-tenants", id}, {"put"}, {"renew"}, {"put", "-tenants", "x"}, {"put", "-tenants", id, "-count", "0"},
		{"loop", "-tenants", id}, {"open", "-tenants", id, "-expect", "maybe"}, {"open", "-tenants", id, "-kind", "x"},
		{"open", "-tenants", id, "extra"}, {"scan"}, {"put", "-x"},
	} {
		err := run(t.Context(), args, func(string) string { return "postgres://u@127.0.0.1:1/x" }, io.Discard)
		if !errors.Is(err, errUsage) {
			t.Errorf("%q: %v, want a usage error", args, err)
		}
	}
	err := run(t.Context(), []string{"open", "-tenants", id}, func(string) string { return "postgres://u:hidden@[" }, io.Discard)
	if err == nil || strings.Contains(err.Error(), "hidden") {
		t.Errorf("a bad URL: %v, want an error without the password", err)
	}
}

// The files are read again each time, so a rotation reaches the running loop.
func TestKeyFilesAreReadAgain(t *testing.T) {
	s := &store{keys: t.TempDir()}
	write := func() {
		for _, p := range []secret.Pair{secret.PairInbound, secret.PairOutbound} {
			pub, prv, _, err := open.GenerateKey(p)
			if err != nil {
				t.Fatal(err)
			}
			for name, b := range map[string][]byte{"public": pub, "private": prv} {
				if err := os.WriteFile(filepath.Join(s.keys, string(p)+"-"+name+".pem"), b, 0o600); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	if _, err := s.sealer(); err == nil {
		t.Error("a sealer without files")
	}
	write()
	if _, err := s.sealer(); err != nil {
		t.Error(err)
	}
	first, err := s.opener(secret.KindInboundHMAC)
	if err != nil {
		t.Fatal(err)
	}
	write()
	second, err := s.opener(secret.KindInboundHMAC)
	if err != nil {
		t.Fatal(err)
	}
	if first.KEKIDs()[0] == second.KEKIDs()[0] {
		t.Error("the opener kept the old key")
	}
}

func TestWaitFor(t *testing.T) {
	file := filepath.Join(t.TempDir(), "stop")
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Millisecond)
	defer cancel()
	if err := waitFor(ctx, file); err == nil {
		t.Error("the file doesn't exist")
	}
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := waitFor(t.Context(), file); err != nil {
		t.Error(err)
	}
}
