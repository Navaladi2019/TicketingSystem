package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func runCheck(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var out, errb bytes.Buffer
	code := run(args, &out, &errb)
	return code, out.String(), errb.String()
}

func TestPassingThemesExitZero(t *testing.T) {
	code, out, errs := runCheck(t, "--themes", "testdata/passing.json")
	if code != 0 || !strings.Contains(out, "3 theme(s) pass") || errs != "" {
		t.Fatalf("code %d out %q err %q", code, out, errs)
	}
}

func TestFailingThemeExitsOneAndNamesTenantAndPair(t *testing.T) {
	code, _, errs := runCheck(t, "--themes", "testdata/failing-after-default-change.json")
	if code != 1 {
		t.Fatalf("code %d, want 1", code)
	}
	for _, want := range []string{"tenant umbrella: light pair text/bg", "tenant umbrella: dark pair text/surface"} {
		if !strings.Contains(errs, want) {
			t.Errorf("stderr lacks %q:\n%s", want, errs)
		}
	}
	if strings.Contains(errs, "tenant acme") {
		t.Errorf("a passing tenant is named:\n%s", errs)
	}
	if strings.Contains(errs, "#191c1e") {
		t.Errorf("a colour value is printed:\n%s", errs)
	}
}

func TestBadInputExitsTwo(t *testing.T) {
	dir := t.TempDir()
	notArray := filepath.Join(dir, "a.json")
	noTenant := filepath.Join(dir, "b.json")
	if err := os.WriteFile(notArray, []byte(`{"light":{}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(noTenant, []byte(`[{"theme":{"light":{}}}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, args := range map[string][]string{
		"no flag":    {},
		"missing":    {"--themes", filepath.Join(dir, "none.json")},
		"not array":  {"--themes", notArray},
		"no tenant":  {"--themes", noTenant},
		"extra args": {"--themes", notArray, "x"},
	} {
		if code, _, _ := runCheck(t, args...); code != 2 {
			t.Errorf("%s: code %d, want 2", name, code)
		}
	}
}

func TestInvalidStoredThemeFails(t *testing.T) {
	p := filepath.Join(t.TempDir(), "c.json")
	if err := os.WriteFile(p, []byte(`[{"tenant":"evil","theme":{"light":{"color-accent":"red;}"}}}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	code, _, errs := runCheck(t, "--themes", p)
	if code != 1 || !strings.Contains(errs, "tenant evil") || strings.Contains(errs, "red;}") {
		t.Fatalf("code %d err %q", code, errs)
	}
}
