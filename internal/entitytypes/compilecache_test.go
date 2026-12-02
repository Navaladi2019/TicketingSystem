package entitytypes

import (
	"maps"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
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
		"fixed": func(v *Version) {
			v.FixedColumns = maps.Clone(v.FixedColumns)
			delete(v.FixedColumns, "requester")
		},
		"states": func(v *Version) {
			v.States.Transitions = append(append([]metadata.Transition(nil), v.States.Transitions...),
				metadata.Transition{From: "closed", To: "draft"})
		},
	} {
		v := versionOf(t)
		mut(v)
		c, err := compile(v)
		if err != nil {
			t.Fatalf("%s: a valid change did not compile: %v", name, err)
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

// Two requests that compile at once get one value (first writer wins).
func TestCompileConcurrentCallsShareOneValue(t *testing.T) {
	t.Parallel()
	v := versionOf(t)
	got := make([]*metadata.Compiled, 8)
	done := make(chan struct{})
	for i := range got {
		go func() {
			defer func() { done <- struct{}{} }()
			got[i], _ = compile(v)
		}()
	}
	for range got {
		<-done
	}
	for i, c := range got {
		if c == nil || c != got[0] {
			t.Fatalf("call %d returned %p, call 0 returned %p", i, c, got[0])
		}
	}
}
