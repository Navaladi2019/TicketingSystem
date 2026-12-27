package server_test

import (
	"fmt"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"go.yaml.in/yaml/v3"

	"github.com/Navaladi2019/TicketingSystem/api"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/idempotency"
	"github.com/Navaladi2019/TicketingSystem/internal/server"
)

// secretMark marks a property of the API file that holds a secret (ADR-023 D7).
const secretMark = "x-nava-secret"

// notSecrets are the properties with a secret's name that hold none.
func notSecrets() map[string]string {
	return map[string]string{
		"#/components/schemas/ExternalConnectionRequest/properties/client_secret_ref":  "the secret's name in the operator's store",
		"#/components/schemas/OperatorExternalConnection/properties/client_secret_ref": "the secret's name in the operator's store",
		"#/components/schemas/EmbeddingClientRegistration/properties/secret_note":      "a fixed hint to rotate the secret",
	}
}

// ownStore are the operator and portal writes with a secret. They don't use the
// idempotency middleware; each names the test that shows its secret isn't stored.
func ownStore() map[string]string {
	return map[string]string{
		"POST /api/v1/operator/embedding-clients": "TestRegisterIntegrationClientReturnsSecretOnceAndBindsOneTenant",
		"POST /api/v1/operator/tenants":           "TestOnboardStoresNoClientSecret",
	}
}

var secretName = regexp.MustCompile(`(?i)secret|password|api_key|credential`)

// secretCheck is one run of the check over an API file.
type secretCheck struct {
	doc        map[string]any
	registered []string          // the patterns given to SecretRoutes
	ownStore   map[string]string // as the function above
	notSecrets map[string]string
}

// problems returns every way in which the API file and the lists disagree.
func (c secretCheck) problems() []string {
	var out []string
	add := func(format string, args ...any) { out = append(out, fmt.Sprintf(format, args...)) }

	withSecret := map[string]bool{}
	paths, _ := c.doc["paths"].(map[string]any)
	for path, v := range paths {
		item, _ := v.(map[string]any)
		for _, method := range []string{"post", "put", "patch", "delete"} {
			op, ok := item[method]
			if !ok || (!c.reaches(op, map[string]bool{}) && !c.reaches(item["parameters"], map[string]bool{})) {
				continue
			}
			route := strings.ToUpper(method) + " " + path
			withSecret[route] = true
			if strings.HasPrefix(path, "/api/v1/") && !strings.HasPrefix(path, server.OperatorPrefix) {
				if !slices.Contains(c.registered, route) {
					add("%s holds a secret but isn't registered with SecretRoutes", route)
				}
			} else if c.ownStore[route] == "" {
				add("%s holds a secret but isn't in ownStore", route)
			}
		}
	}
	for _, route := range slices.Concat(c.registered, slices.Collect(maps.Keys(c.ownStore))) {
		if !withSecret[route] {
			add("%s is listed but holds no property marked %s", route, secretMark)
		}
	}

	named := map[string]bool{}
	c.eachProperty(c.doc, "#", func(at, name string, schema any) {
		if m, ok := schema.(map[string]any); ok {
			if v, has := m[secretMark]; has && v != true {
				add("%s: %s = %v, want true or no mark", at, secretMark, v)
			}
		}
		if !secretName.MatchString(name) {
			return
		}
		named[at] = true
		switch marked, listed := c.marked(schema, map[string]bool{}), c.notSecrets[at] != ""; {
		case !marked && !listed:
			add("%s has a secret's name but neither %s nor an entry in notSecrets", at, secretMark)
		case marked && listed:
			add("%s is marked and in notSecrets", at)
		}
	})
	for at := range c.notSecrets {
		if !named[at] {
			add("%s is in notSecrets but not in the API file", at)
		}
	}
	slices.Sort(out)
	return out
}

// reaches reports whether v or anything below it, through $ref too, is marked.
func (c secretCheck) reaches(v any, seen map[string]bool) bool {
	switch v := v.(type) {
	case []any:
		return slices.ContainsFunc(v, func(e any) bool { return c.reaches(e, seen) })
	case map[string]any:
		if v[secretMark] == true {
			return true
		}
		if ref, ok := v["$ref"].(string); ok && !seen[ref] {
			seen[ref] = true
			if c.reaches(c.resolve(ref), seen) {
				return true
			}
		}
		for _, e := range v {
			if c.reaches(e, seen) {
				return true
			}
		}
	}
	return false
}

// marked reports whether a property's own schema is marked: itself, or what it
// refers to or is combined from.
func (c secretCheck) marked(v any, seen map[string]bool) bool {
	m, ok := v.(map[string]any)
	if !ok {
		return false
	}
	if m[secretMark] == true {
		return true
	}
	if ref, ok := m["$ref"].(string); ok && !seen[ref] {
		seen[ref] = true
		if c.marked(c.resolve(ref), seen) {
			return true
		}
	}
	for _, k := range []string{"allOf", "oneOf", "anyOf"} {
		parts, _ := m[k].([]any)
		if slices.ContainsFunc(parts, func(p any) bool { return c.marked(p, seen) }) {
			return true
		}
	}
	return false
}

// resolve returns what a reference within the file points to. A reference it
// can't follow would hide a mark, so it panics.
func (c secretCheck) resolve(ref string) any {
	path, ok := strings.CutPrefix(ref, "#/")
	if !ok {
		panic("not a reference within the file: " + ref)
	}
	var v any = c.doc
	for part := range strings.SplitSeq(path, "/") {
		m, _ := v.(map[string]any)
		if v, ok = m[strings.NewReplacer("~1", "/", "~0", "~").Replace(part)]; !ok {
			panic("no such target: " + ref)
		}
	}
	return v
}

// eachProperty calls f for every entry of every "properties" object in v.
func (c secretCheck) eachProperty(v any, at string, f func(at, name string, schema any)) {
	switch v := v.(type) {
	case []any:
		for i, e := range v {
			c.eachProperty(e, fmt.Sprintf("%s/%d", at, i), f)
		}
	case map[string]any:
		for k, e := range v {
			if props, ok := e.(map[string]any); ok && k == "properties" {
				for name, schema := range props {
					f(at+"/properties/"+name, name, schema)
				}
			}
			c.eachProperty(e, at+"/"+k, f)
		}
	}
}

func parseAPI(t *testing.T, data []byte) map[string]any {
	t.Helper()
	var doc map[string]any
	if err := yaml.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	return doc
}

// ADR-023 D7: a write whose request or response holds a secret is registered
// with SecretRoutes, so the idempotency store never keeps the secret.
func TestEverySecretRouteIsRegistered(t *testing.T) {
	t.Parallel()
	core, err := api.Files.ReadFile(api.SpecFile)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range (secretCheck{parseAPI(t, core), server.SecretRoutes(), ownStore(), notSecrets()}).problems() {
		t.Error(p)
	}
	portal, err := os.ReadFile("../../api/portal.openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range (secretCheck{doc: parseAPI(t, portal)}).problems() {
		t.Errorf("portal: %s", p)
	}

	// The tests that ownStore names exist.
	files, err := filepath.Glob("*_test.go")
	if err != nil {
		t.Fatal(err)
	}
	var tests strings.Builder
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		tests.Write(b)
	}
	for route, name := range ownStore() {
		if !strings.Contains(tests.String(), "\nfunc "+name+"(t *testing.T)") {
			t.Errorf("%s names %s, which isn't a test of this package", route, name)
		}
	}
}

// The check itself, on small API files.
func TestSecretCheck(t *testing.T) {
	t.Parallel()
	const route = "POST /api/v1/things"
	// file is an API file with one write, whose request body is schema.
	file := func(path, schema, components string) string {
		return "paths:\n  " + path + ":\n    post:\n      requestBody: {content: {application/json: {schema: " + schema + "}}}\n" +
			"components:\n  schemas:\n    Plain: {type: object, properties: {name: {type: string}}}\n" + components
	}
	const mark = "{type: string, x-nava-secret: true}"
	direct := "{properties: {api_key: " + mark + "}}"
	const refs = "    Outer: {properties: {inner: {$ref: '#/components/schemas/Inner'}}}\n" +
		"    Inner: {properties: {token: " + mark + "}}\n"
	const outer = "{$ref: '#/components/schemas/Outer'}"
	unregistered := route + " holds a secret but isn't registered"

	for name, tc := range map[string]struct {
		doc        string
		registered []string
		own, not   map[string]string
		want       string // part of the only problem; empty: none
	}{
		"marked and registered":     {doc: file("/api/v1/things", direct, ""), registered: []string{route}},
		"no secret, not registered": {doc: file("/api/v1/things", "{$ref: '#/components/schemas/Plain'}", "")},

		"marked, not registered": {doc: file("/api/v1/things", direct, ""), want: unregistered},
		"two refs deep":          {doc: file("/api/v1/things", outer, refs), want: unregistered},
		"through allOf":          {doc: file("/api/v1/things", "{allOf: [{type: object}, "+outer+"]}", refs), want: unregistered},
		"through oneOf":          {doc: file("/api/v1/things", "{oneOf: [{type: object}, "+outer+"]}", refs), want: unregistered},
		"through an array":       {doc: file("/api/v1/things", "{type: array, items: "+outer+"}", refs), want: unregistered},
		"beside a schema that refers to itself": {
			doc:  file("/api/v1/things", "{$ref: '#/components/schemas/Tree'}", "    Tree: {properties: {child: {$ref: '#/components/schemas/Tree'}, token: "+mark+"}}\n"),
			want: unregistered,
		},
		"in a response only": {
			doc: "paths:\n  /api/v1/things:\n    post:\n      responses: {'201': {$ref: '#/components/responses/Made'}}\n" +
				"components:\n  responses:\n    Made: {content: {application/json: {schema: " + direct + "}}}\n",
			want: unregistered,
		},
		"registered without a secret": {
			doc: file("/api/v1/things", "{$ref: '#/components/schemas/Plain'}", ""), registered: []string{route},
			want: route + " is listed but holds no property marked",
		},
		"registered but not in the file": {doc: file("/api/v1/things", direct, ""), registered: []string{route, "PUT /api/v1/gone"}, want: "PUT /api/v1/gone is listed"},

		"unmarked api_key":         {doc: file("/api/v1/things", "{properties: {api_key: {type: string}}}", ""), want: "properties/api_key has a secret's name"},
		"unmarked, in other case":  {doc: file("/api/v1/things", "{properties: {userPassword: {type: string}}}", ""), want: "properties/userPassword has a secret's name"},
		"unmarked, used by nobody": {doc: file("/api/v1/things", "{type: object}", "    Unused: {properties: {credentials: {type: string}}}\n"), want: "properties/credentials has a secret's name"},
		"unmarked, with a reason": {
			doc: file("/api/v1/things", "{type: object}", "    X: {properties: {secret_note: {type: string}}}\n"),
			not: map[string]string{"#/components/schemas/X/properties/secret_note": "a hint"},
		},
		"a reason for nothing": {doc: file("/api/v1/things", "{type: object}", ""), not: map[string]string{"#/gone": "a hint"}, want: "#/gone is in notSecrets but not in the API file"},
		"marked and a reason": {
			doc: file("/api/v1/things", "{type: object}", "    X: {properties: {secret: "+mark+"}}\n"),
			not: map[string]string{"#/components/schemas/X/properties/secret": "a hint"}, want: "is marked and in notSecrets",
		},
		"marked by its ref": {
			doc: file("/api/v1/things", "{properties: {password: {$ref: '#/components/schemas/P'}}}", "    P: "+mark+"\n"), registered: []string{route},
		},
		"a mark that isn't true": {doc: file("/api/v1/things", "{properties: {token: {x-nava-secret: 'yes'}}}", ""), want: "want true or no mark"},

		"an operator route, not listed": {doc: file("/api/v1/operator/things", direct, ""), want: "POST /api/v1/operator/things holds a secret but isn't in ownStore"},
		"an operator route, listed":     {doc: file("/api/v1/operator/things", direct, ""), own: map[string]string{"POST /api/v1/operator/things": "TestX"}},
	} {
		got := secretCheck{parseAPI(t, []byte(tc.doc)), tc.registered, tc.own, tc.not}.problems()
		if tc.want == "" && len(got) != 0 {
			t.Errorf("%s: %q, want none", name, got)
		}
		if tc.want != "" && (len(got) != 1 || !strings.Contains(got[0], tc.want)) {
			t.Errorf("%s: %q, want one with %q", name, got, tc.want)
		}
	}
}

// The pepper reaches the idempotency middleware, which refuses a short one.
func TestNewHandlerRefusesAShortPepper(t *testing.T) {
	t.Parallel()
	pool, err := pgxpool.New(t.Context(), "postgres://nobody@127.0.0.1:1/none")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	for n, ok := range map[int]bool{idempotency.MinPepperSize - 1: false, idempotency.MinPepperSize: true} {
		_, err := newTestHandler(slog.New(slog.DiscardHandler), newTripwireTelemetry(t), outsideAndStaff{}, stubPaths{},
			server.WithPool(pool), server.WithAllocatorPool(pool), server.WithFingerprintPepper(make([]byte, n)))
		if (err == nil) != ok {
			t.Errorf("%d bytes: %v, want accepted = %v", n, err, ok)
		}
	}
}
