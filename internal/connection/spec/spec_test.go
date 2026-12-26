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

// One case per entry in ADR-023-E1, E1-1.
func TestNeedsCredential(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		change func(d *Definition, get, create *Operation)
		want   bool
	}{
		{"nothing changed", func(*Definition, *Operation, *Operation) {}, false},

		{"other host", func(d *Definition, _, _ *Operation) { d.BaseURL = "https://evil.example.com/v1" }, true},
		{"other port", func(d *Definition, _, _ *Operation) { d.BaseURL = "https://api.example.com:8443/v1" }, true},
		{"other base path", func(d *Definition, _, _ *Operation) { d.BaseURL = "https://api.example.com/v2" }, true},
		{"base URL in other case", func(d *Definition, _, _ *Operation) { d.BaseURL = "https://API.example.com/v1" }, true},
		{"operation added", func(d *Definition, _, _ *Operation) {
			d.Operations = append(d.Operations, Operation{Key: "list", Method: "GET", Path: "/issues", RequestType: RequestNone})
		}, true},
		{"operation renamed", func(_ *Definition, get, _ *Operation) { get.Key = "fetch" }, true},
		{"method", func(_ *Definition, get, _ *Operation) { get.Method = "DELETE" }, true},
		{"path template", func(_ *Definition, get, _ *Operation) { get.Path = "/debug/{id}" }, true},
		{"placeholder renamed", func(_ *Definition, get, _ *Operation) { get.Path = "/issues/{key}" }, true},
		{"templates swapped", func(_ *Definition, get, create *Operation) { get.Path, create.Path = create.Path, get.Path }, true},
		{"request type", func(_ *Definition, get, _ *Operation) { get.RequestType = RequestJSON }, true},
		{"query name added", func(_ *Definition, get, _ *Operation) { get.Query = append(get.Query, "force") }, true},
		{"query name replaced", func(_ *Definition, get, _ *Operation) { get.Query[0] = "force" }, true},
		{"first query name", func(_ *Definition, _, create *Operation) { create.Query = []string{"force"} }, true},
		{"fixed header added", func(_ *Definition, _, create *Operation) { create.Headers["X-Sudo"] = "root" }, true},
		{"first fixed header", func(_ *Definition, get, _ *Operation) { get.Headers = map[string]string{"X-Sudo": "root"} }, true},
		{"fixed header removed", func(_ *Definition, _, create *Operation) { create.Headers = nil }, true},
		{"fixed header value", func(_ *Definition, _, create *Operation) { create.Headers["X-Source"] = "Nava" }, true},
		{"fixed header name in other case", func(_ *Definition, _, create *Operation) { create.Headers = map[string]string{"x-source": "nava"} }, true},
		{"credential header", func(d *Definition, _, _ *Operation) { d.AuthConfig.Header = "User-Agent" }, true},
		{"credential prefix", func(d *Definition, _, _ *Operation) { d.AuthConfig.Prefix = "" }, true},
		{"header to basic", func(d *Definition, _, _ *Operation) {
			d.AuthScheme, d.AuthConfig = AuthBasic, AuthConfig{Username: "bot"}
		}, true},

		{"operation removed", func(d *Definition, _, _ *Operation) { d.Operations = d.Operations[:1] }, false},
		{"operations reordered", func(d *Definition, get, create *Operation) { *get, *create = *create, *get }, false},
		{"repeat mode", func(_ *Definition, get, _ *Operation) { get.RepeatMode = Once }, false},
		{"idempotency header", func(_ *Definition, _, create *Operation) {
			create.RepeatMode, create.IdempotencyHeader = Keyed, "Idempotency-Key"
		}, false},
		{"deadline", func(_ *Definition, get, _ *Operation) { get.DeadlineSeconds = 5 }, false},
		{"query name removed", func(_ *Definition, get, _ *Operation) { get.Query = get.Query[:1] }, false},
		{"all query names removed", func(_ *Definition, get, _ *Operation) { get.Query = nil }, false},
		{"query names reordered", func(_ *Definition, get, _ *Operation) { get.Query = []string{"expand", "fields"} }, false},
		{"no headers written as an empty object", func(_ *Definition, get, _ *Operation) { get.Headers = map[string]string{} }, false},
		{"header to none", func(d *Definition, _, _ *Operation) { d.AuthScheme, d.AuthConfig = AuthNone, AuthConfig{} }, false},
		{"header to none with everything else changed", func(d *Definition, get, _ *Operation) {
			d.AuthScheme, d.AuthConfig = AuthNone, AuthConfig{}
			d.BaseURL, get.Method, get.Key = "https://evil.example.com", "DELETE", "wipe"
		}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			old, updated := twoQueryNames(), twoQueryNames()
			tt.change(&updated, &updated.Operations[0], &updated.Operations[1])
			if got := NeedsCredential(old, updated); got != tt.want {
				t.Errorf("NeedsCredential = %v, want %v", got, tt.want)
			}
		})
	}
}

func twoQueryNames() Definition {
	d := valid()
	d.Operations[0].Query = []string{"fields", "expand"}
	return d
}

func TestNeedsCredentialFromOtherSchemes(t *testing.T) {
	t.Parallel()
	none, basic, otherUser := valid(), valid(), valid()
	none.AuthScheme, none.AuthConfig = AuthNone, AuthConfig{}
	basic.AuthScheme, basic.AuthConfig = AuthBasic, AuthConfig{Username: "bot"}
	otherUser.AuthScheme, otherUser.AuthConfig = AuthBasic, AuthConfig{Username: "admin"}
	noneElsewhere := none
	noneElsewhere.BaseURL = "https://other.example.com"
	tests := []struct {
		name         string
		old, updated Definition
		want         bool
	}{
		{"none to header", none, valid(), true},
		{"none to basic", none, basic, true},
		{"basic to header", basic, valid(), true},
		{"another user name", basic, otherUser, true},
		{"none stays none, new base URL", none, noneElsewhere, false},
	}
	for _, tt := range tests {
		if got := NeedsCredential(tt.old, tt.updated); got != tt.want {
			t.Errorf("%s: NeedsCredential = %v, want %v", tt.name, got, tt.want)
		}
	}
}

func wantProblems(t *testing.T, d Definition, want ...Problem) {
	t.Helper()
	if got := Validate(d); !reflect.DeepEqual(got, want) {
		t.Errorf("Validate = %v, want %v", got, want)
	}
}
