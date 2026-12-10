package main

import (
	"os"
	"path/filepath"
	"testing"
)

// The checked-in defaults_gen.go is exactly what the generator writes from tokens/defaults.json.
func TestGeneratedFileIsCurrent(t *testing.T) {
	out := filepath.Join(t.TempDir(), "defaults_gen.go")
	if err := run([]string{"../../../../tokens/defaults.json", out}); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile("../defaults_gen.go")
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(want) {
		t.Fatal("internal/tenantsettings/theme/defaults_gen.go is stale: run go generate ./internal/tenantsettings/theme/")
	}
}

func TestRunRefusals(t *testing.T) {
	dir := t.TempDir()
	bad := filepath.Join(dir, "bad.json")
	noDark := filepath.Join(dir, "nodark.json")
	if err := os.WriteFile(bad, []byte(`[`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(noDark, []byte(`{"light":{"a":"b"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "o.go")
	for name, args := range map[string][]string{
		"no args":      {},
		"missing file": {filepath.Join(dir, "none.json"), out},
		"bad json":     {bad, out},
		"no dark mode": {noDark, out},
		"bad output":   {noDark, filepath.Join(dir, "no", "such", "dir", "o.go")},
	} {
		if err := run(args); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	if title("dark") != "Dark" {
		t.Error("title")
	}
}
