package entitytypes

import (
	"testing"
)

func versionOf(t *testing.T) *Version {
	t.Helper()
	d := template(t)
	return &Version{Key: d.Key, Version: 1, Schema: d.Schema, NumberPrefix: d.NumberPrefix,
		NumberingMode: d.NumberingMode, FixedColumns: d.FixedColumns, States: d.States}
}

// TICK-1245: a list compiled the same stored version on every request.
func TestCompileReusesTheCompiledVersion(t *testing.T) {
	t.Parallel()
	a, err := compile(versionOf(t))
	if err != nil {
		t.Fatal(err)
	}
	b, err := compile(versionOf(t))
	if err != nil {
		t.Fatal(err)
	}
	if a != b {
		t.Error("the same definition compiled twice")
	}
}

func TestCompileCacheKeysOnEveryInput(t *testing.T) {
	t.Parallel()
	base, err := compile(versionOf(t))
	if err != nil {
		t.Fatal(err)
	}
	for name, mut := range map[string]func(*Version){
		"key":    func(v *Version) { v.Key += "x" },
		"prefix": func(v *Version) { v.NumberPrefix += "Z" },
		"mode":   func(v *Version) { v.NumberingMode = "gapless" },
		"schema": func(v *Version) { v.Schema = append([]byte(nil), v.Schema...); v.Schema = append(v.Schema, ' ') },
		"fixed":  func(v *Version) { v.FixedColumns = map[string]string{"zz": "title"} },
	} {
		v := versionOf(t)
		mut(v)
		c, err := compile(v)
		if err != nil {
			continue // a mutation the compiler rejects cannot share an entry
		}
		if c == base {
			t.Errorf("%s: a different definition got the cached one", name)
		}
	}
}

func TestCompileDoesNotCacheFailures(t *testing.T) {
	t.Parallel()
	v := versionOf(t)
	v.Schema = []byte(`{"type":"array"}`)
	for range 2 {
		if _, err := compile(v); err == nil {
			t.Fatal("a schema that does not compile was accepted")
		}
	}
}
