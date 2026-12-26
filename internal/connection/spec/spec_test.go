package spec

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"
)

// valid returns a definition that Validate accepts; tests change one thing.
func valid() Definition {
	return Definition{
		BaseURL:    "https://api.example.com/v1",
		AuthScheme: AuthHeader,
		AuthConfig: AuthConfig{Header: "Authorization", Prefix: "Bearer"},
		Operations: []Operation{
			{Key: "get_issue", Method: "GET", Path: "/issues/{id}", Query: []string{"fields"}, RequestType: RequestNone},
			{Key: "create_issue", Method: "POST", Path: "/issues", Headers: map[string]string{"X-Source": "nava"}, RequestType: RequestJSON},
		},
	}
}

func TestDefinitionJSON(t *testing.T) {
	t.Parallel()
	const doc = `{"base_url":"https://api.example.com","auth_scheme":"basic","auth_config":{"username":"bot"},` +
		`"operations":[{"key":"pay","method":"POST","path":"/pay","query":["q"],"headers":{"X-A":"1"},` +
		`"request_type":"json","repeat_mode":"keyed","idempotency_header":"Idempotency-Key","deadline_seconds":20}]}`
	var d Definition
	if err := json.Unmarshal([]byte(doc), &d); err != nil {
		t.Fatal(err)
	}
	if p := Validate(d); p != nil {
		t.Errorf("Validate = %v, want none", p)
	}
	out, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	if string(out) != doc {
		t.Errorf("round trip:\n got %s\nwant %s", out, doc)
	}
}

func TestEffectiveRepeatMode(t *testing.T) {
	t.Parallel()
	for method, want := range map[string]RepeatMode{
		"GET": Repeatable, "HEAD": Repeatable, "PUT": Repeatable, "DELETE": Repeatable,
		"POST": Once, "PATCH": Once, "BREW": Once,
	} {
		if got := (Operation{Method: method}).EffectiveRepeatMode(); got != want {
			t.Errorf("%s: default %q, want %q", method, got, want)
		}
	}
	if got := (Operation{Method: "GET", RepeatMode: Once}).EffectiveRepeatMode(); got != Once {
		t.Errorf("explicit mode: got %q, want once", got)
	}
}

func TestDeadline(t *testing.T) {
	t.Parallel()
	if got := (Operation{}).Deadline(); got != 10*time.Second {
		t.Errorf("default = %v, want 10s", got)
	}
	if got := (Operation{DeadlineSeconds: 30}).Deadline(); got != 30*time.Second {
		t.Errorf("30 = %v, want 30s", got)
	}
}

func TestNeedsCredential(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		change func(*Definition)
		want   bool
	}{
		{"nothing changed", func(*Definition) {}, false},
		// A1-2
		{"other host", func(d *Definition) { d.BaseURL = "https://evil.example.com/v1" }, true},
		{"other port", func(d *Definition) { d.BaseURL = "https://api.example.com:8443/v1" }, true},
		{"other base path", func(d *Definition) { d.BaseURL = "https://api.example.com/v2" }, true},
		// A1-3
		{"operation added", func(d *Definition) {
			d.Operations = append(d.Operations, Operation{Key: "list", Method: "GET", Path: "/issues", RequestType: RequestNone})
		}, true},
		{"operation renamed", func(d *Definition) { d.Operations[0].Key = "fetch" }, true},
		{"template changed", func(d *Definition) { d.Operations[0].Path = "/debug/{id}" }, true},
		{"placeholder renamed", func(d *Definition) { d.Operations[0].Path = "/issues/{key}" }, true},
		{"templates swapped", func(d *Definition) {
			d.Operations[0].Path, d.Operations[1].Path = d.Operations[1].Path, d.Operations[0].Path
		}, true},
		{"operation removed", func(d *Definition) { d.Operations = d.Operations[:1] }, false},
		{"operations reordered", func(d *Definition) {
			d.Operations[0], d.Operations[1] = d.Operations[1], d.Operations[0]
		}, false},
		// Not in A1-2 or A1-3: the credential goes to the same place.
		{"method, query, headers, mode, deadline", func(d *Definition) {
			o := &d.Operations[0]
			o.Method, o.Query, o.Headers = "PUT", []string{"x"}, map[string]string{"X-B": "2"}
			o.RepeatMode, o.DeadlineSeconds = Once, 5
		}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			updated := valid()
			tt.change(&updated)
			if got := NeedsCredential(valid(), updated); got != tt.want {
				t.Errorf("NeedsCredential = %v, want %v", got, tt.want)
			}
		})
	}
}

func wantProblems(t *testing.T, d Definition, want ...Problem) {
	t.Helper()
	if got := Validate(d); !reflect.DeepEqual(got, want) {
		t.Errorf("Validate = %v, want %v", got, want)
	}
}
