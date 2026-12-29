package api_test

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"unicode"

	"go.yaml.in/yaml/v3"

	"github.com/Navaladi2019/TicketingSystem/api"
)

// CI-N6 (ADR-007-A3 A3-6, A3-7; TICK-1898): no operator route returns, sets or
// resets a credential that can read a tenant's tickets, unless support access
// (approved) or one of the routes TICK-1874 still has to close (open).

const (
	operatorPrefix   = "/api/v1/operator/"
	credentialMark   = "x-nava-operator-credential"
	credentialNone   = "none"
	credentialOK     = "approved"
	credentialOpen   = "open:TICK-1874"
	componentSchemas = "#/components/schemas/"
)

// openOperations are the only operations that may be, and must be, marked
// open. TICK-1874 takes a name out when it closes the route.
func openOperations() []string {
	return []string{"createExternalConnection", "putExternalConnection", "registerEmbeddingClient"}
}

// approvedOperations are the only operations that may be marked approved: a
// support access that the tenant allowed (A3-7). S100 and S101 add the first.
func approvedOperations() []string { return nil }

// notSecretFields are the reply properties with a secret's name that hold
// none, as "<component schema>.<property>". One that matches nothing fails.
func notSecretFields() map[string]string {
	return map[string]string{
		"OperatorExternalConnection.client_secret_ref": "the name of a file on the server, not the secret in it",
		"FieldError.token": "the name of a design token of the theme, in an entry of Problem.errors",
	}
}

// credentialCheck is one run over a bundled definition.
type credentialCheck struct {
	doc        map[string]any
	open       []string
	approved   []string
	exceptions map[string]string

	problems []string
	isOpen   []string // the operations reported as open
	used     map[string]bool
}

func (c *credentialCheck) fail(format string, args ...any) {
	c.problems = append(c.problems, fmt.Sprintf(format, args...))
}

func (c *credentialCheck) run() {
	c.used = map[string]bool{}
	operations := 0
	paths := object(c.doc["paths"])
	for _, path := range sortedKeys(paths) {
		if !strings.HasPrefix(path, operatorPrefix) {
			continue
		}
		item := object(paths[path])
		for _, method := range []string{"get", "put", "post", "delete", "options", "head", "patch", "trace"} {
			if op := object(item[method]); op != nil {
				operations++
				c.operation(strings.ToUpper(method)+" "+path, op)
			}
		}
	}
	if operations == 0 {
		c.fail("the definition has no operation under %s", operatorPrefix)
		return
	}
	for _, name := range sortedKeys(c.exceptions) {
		if !c.used[name] {
			c.fail("exception %s matches no reply any more: remove it", name)
		}
	}
}

func (c *credentialCheck) operation(route string, op map[string]any) {
	id, _ := op["operationId"].(string)
	where := route + " (" + id + ")"
	mark, marked := op[credentialMark]
	known := slices.Contains(c.open, id)
	switch {
	case !marked:
		c.fail("%s has no %s", where, credentialMark)
	case mark == credentialOpen && !known:
		c.fail("%s is marked %s, but only %v may be", where, credentialOpen, c.open)
	case mark == credentialOpen:
		c.isOpen = append(c.isOpen, id)
	case mark == credentialOK && !slices.Contains(c.approved, id):
		c.fail("%s is marked %s, but only %v may be", where, credentialOK, c.approved)
	case mark != credentialNone && mark != credentialOK:
		c.fail("%s: %s is %v, want %s, %s or %s", where, credentialMark, mark, credentialNone, credentialOK, credentialOpen)
	case known:
		c.fail("%s is a known open route but is marked %v: TICK-1874 closes it", where, mark)
	}
	if mark == credentialOK && slices.Contains(c.approved, id) {
		return
	}
	responses := object(op["responses"])
	for _, status := range sortedKeys(responses) {
		c.response(where+" "+status, object(responses[status]))
	}
}

func (c *credentialCheck) response(where string, r map[string]any) {
	r = c.follow(where, r)
	headers := object(r["headers"])
	for _, name := range sortedKeys(headers) {
		if strings.EqualFold(name, "Set-Cookie") || strings.EqualFold(name, "Authorization") || secretLikeName(name) {
			c.fail("%s: header %s can hold a secret", where, name)
		}
		h := c.follow(where, object(headers[name]))
		c.schema(where+" header "+name, "", h["schema"], map[string]bool{})
		c.content(where+" header "+name, h)
	}
	c.content(where, r)
}

func (c *credentialCheck) content(where string, holder map[string]any) {
	content := object(holder["content"])
	for _, media := range sortedKeys(content) {
		c.schema(where+" "+media, "", object(content[media])["schema"], map[string]bool{})
	}
}

// schema walks one schema. at is the component schema and the path below it;
// seen holds the references already followed in this reply.
func (c *credentialCheck) schema(where, at string, v any, seen map[string]bool) {
	s := object(v)
	if s == nil {
		return // true, false or absent
	}
	if why := secretMark(s); why != "" {
		c.fail("%s: %s is marked %s", where, at, why)
	}
	if ref, ok := s["$ref"].(string); ok && !seen[ref] {
		seen[ref] = true
		target := c.resolve(ref)
		if target == nil {
			c.fail("%s: %s doesn't resolve", where, ref)
		}
		c.schema(where, strings.TrimPrefix(ref, componentSchemas), target, seen)
	}
	props := object(s["properties"])
	for _, name := range sortedKeys(props) {
		field := at + "." + name
		if secretLikeName(name) {
			if _, ok := c.exceptions[field]; ok {
				c.used[field] = true
			} else {
				c.fail("%s: property %s has a secret's name", where, field)
			}
		}
		c.schema(where, field, props[name], seen)
	}
	for _, key := range []string{"items", "additionalProperties", "unevaluatedProperties", "unevaluatedItems", "contains", "if", "then", "else", "not"} {
		c.schema(where, at+"."+key, s[key], seen)
	}
	for _, key := range []string{"allOf", "anyOf", "oneOf", "prefixItems"} {
		list, _ := s[key].([]any)
		for _, sub := range list {
			// The branches are the same object, so they keep its name.
			c.schema(where, at, sub, seen)
		}
	}
	for _, key := range []string{"patternProperties", "dependentSchemas"} {
		subs := object(s[key])
		for _, name := range sortedKeys(subs) {
			c.schema(where, at+"."+key, subs[name], seen)
		}
	}
}

// follow resolves a response or a header that is a reference.
func (c *credentialCheck) follow(where string, v map[string]any) map[string]any {
	ref, ok := v["$ref"].(string)
	if !ok {
		return v
	}
	target := c.resolve(ref)
	if target == nil {
		c.fail("%s: %s doesn't resolve", where, ref)
	}
	return target
}

func (c *credentialCheck) resolve(ref string) map[string]any {
	rest, ok := strings.CutPrefix(ref, "#/")
	if !ok {
		return nil
	}
	at := c.doc
	for _, part := range strings.Split(rest, "/") {
		at = object(at[strings.NewReplacer("~1", "/", "~0", "~").Replace(part)])
	}
	return at
}

func secretMark(s map[string]any) string {
	if m, ok := s["x-nava-secret"]; ok && m != false {
		return "x-nava-secret"
	}
	if s["writeOnly"] == true {
		return "writeOnly"
	}
	if s["format"] == "password" {
		return "format: password"
	}
	return ""
}

// secretLikeName reports whether a property's or header's name holds one of
// the words, or some of the words next to each other, that name a secret.
func secretLikeName(name string) bool {
	words := nameWords(name)
	for i, w := range words {
		switch w {
		case "secret", "secrets", "password", "passwords", "passwd", "pwd", "passphrase", "passcode", "token", "tokens",
			"jwt", "credential", "credentials", "otp", "bearer", "cookie", "cookies", "assertion":
			return true
		case "key", "keys":
			if i > 0 && slices.Contains([]string{"api", "app", "access", "private", "signing", "encryption", "client", "support", "session"}, words[i-1]) {
				return true
			}
		case "link", "links", "url", "urls", "code", "codes":
			if i > 0 && slices.Contains([]string{"magic", "invite", "invitation", "login", "signin", "reset", "activation", "recovery", "verification"}, words[i-1]) {
				return true
			}
			if i > 1 && slices.Contains([]string{"sign in", "log in", "one time"}, words[i-2]+" "+words[i-1]) {
				return true
			}
		}
	}
	return false
}

// nameWords splits at _, - and capitals, in lower case. A run of capitals is
// one word: APIKey is api, key.
func nameWords(name string) []string {
	var words []string
	var word []rune
	end := func() {
		if len(word) > 0 {
			words = append(words, strings.ToLower(string(word)))
			word = nil
		}
	}
	runes := []rune(name)
	for i, r := range runes {
		if r == '_' || r == '-' {
			end()
			continue
		}
		if unicode.IsUpper(r) && i > 0 &&
			(!unicode.IsUpper(runes[i-1]) || (i+1 < len(runes) && unicode.IsLower(runes[i+1]))) {
			end()
		}
		word = append(word, r)
	}
	end()
	return words
}

func object(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

func sortedKeys[V any](m map[string]V) []string { return slices.Sorted(maps.Keys(m)) }

func TestNoOperatorOperationHandsOutACredential(t *testing.T) {
	t.Parallel()
	data, err := api.Files.ReadFile(api.SpecFile)
	if err != nil {
		t.Fatal(err)
	}
	c := credentialCheck{doc: load(t, data), open: openOperations(), approved: approvedOperations(), exceptions: notSecretFields()}
	c.run()
	for _, p := range c.problems {
		t.Error(p)
	}
	for _, id := range c.isOpen {
		t.Logf("%s: open, TICK-1874", id)
	}
}

// Every rule of the check has an example that breaks only that rule.
func TestOperatorCredentialCheckFindsEachMistake(t *testing.T) {
	t.Parallel()
	// def is a definition with two operator operations; reply is the YAML flow
	// map of the first one's 200, more is added to components.
	def := func(mark, reply, more string) string {
		return `
paths:
  /api/v1/operator/things:
    get: {operationId: listThings, ` + mark + `, responses: {"200": ` + reply + `}}
  /api/v1/operator/doors:
    post: {operationId: openDoor, x-nava-operator-credential: "open:TICK-1874", responses: {"201": {description: ok,
      content: {application/json: {schema: {$ref: "#/components/schemas/Ref"}}}}}}
  /api/v1/other:
    get: {operationId: other, responses: {"200": {headers: {Set-Cookie: {}}}}}
components:
  schemas:
    Ref: {type: object, properties: {secret_ref: {type: string}}}
    Loop: {type: object, properties: {next: {$ref: "#/components/schemas/Loop"}}}
` + more
	}
	const none = `x-nava-operator-credential: none`
	const approved = `x-nava-operator-credential: approved`
	body := func(schema string) string {
		return `{content: {application/json: {schema: {allOf: [{$ref: "#/components/schemas/Ref"}, ` + schema + `]}}}}`
	}
	props := func(p string) string { return body(`{properties: {` + p + `}}`) }
	fine := props("id: {type: string}, next: {$ref: '#/components/schemas/Loop'}")

	for name, tc := range map[string]struct{ doc, want string }{
		"nothing wrong":             {def(none, fine, ""), ""},
		"approved may hold one":     {strings.NewReplacer("id: {", "token: {", "listThings", "openSupport").Replace(def(approved, fine, "")), ""},
		"approved but not listed":   {def(approved, fine, ""), "listThings) is marked approved, but only [openSupport] may be"},
		"no marker":                 {def("summary: x", fine, ""), "listThings) has no x-nava-operator-credential"},
		"another marker":            {def("x-nava-operator-credential: maybe", fine, ""), "is maybe, want"},
		"open for another issue":    {def("x-nava-operator-credential: 'open:TICK-1'", fine, ""), "is open:TICK-1, want"},
		"a new open operation":      {def("x-nava-operator-credential: 'open:TICK-1874'", fine, ""), "listThings) is marked open:TICK-1874, but only [openDoor] may be"},
		"an open one marked none":   {strings.Replace(def(none, fine, ""), `"open:TICK-1874"`, "none", 1), "openDoor) is a known open route but is marked none"},
		"an open one with a secret": {strings.Replace(def(none, fine, ""), "description: ok", "headers: {X-Api-Key: {}}", 1), "openDoor) 201: header X-Api-Key"},
		"an unused exception":       {strings.Replace(def(none, fine, ""), "secret_ref", "other", 1), "exception Ref.secret_ref matches no reply"},
		"no operator operation":     {strings.ReplaceAll(def(none, fine, ""), operatorPrefix, "/api/v1/x/"), "no operation under"},
		"a dead reference":          {def(none, props("a: {$ref: '#/components/schemas/Gone'}"), ""), "Gone doesn't resolve"},

		"a secret name":              {def(none, props("client_secret: {}"), ""), "property .client_secret"},
		"marked x-nava-secret":       {def(none, props("a: {x-nava-secret: true}"), ""), "is marked x-nava-secret"},
		"marked writeOnly":           {def(none, props("a: {writeOnly: true}"), ""), "is marked writeOnly"},
		"format password":            {def(none, props("a: {format: password}"), ""), "is marked format: password"},
		"header Set-Cookie":          {def(none, strings.Replace(fine, "{content", "{headers: {set-cookie: {}}, content", 1), ""), "header set-cookie can"},
		"header Authorization":       {def(none, strings.Replace(fine, "{content", "{headers: {Authorization: {}}, content", 1), ""), "header Authorization can"},
		"header with a secret name":  {def(none, strings.Replace(fine, "{content", "{headers: {X-Session-Token: {}}, content", 1), ""), "header X-Session-Token can"},
		"header with a marked value": {def(none, strings.Replace(fine, "{content", "{headers: {X-A: {schema: {writeOnly: true}}}, content", 1), ""), "header X-A"},
		"header behind a $ref": {def(none, strings.Replace(fine, "{content", "{headers: {X-A: {$ref: '#/components/headers/H'}}, content", 1),
			"  headers: {H: {schema: {format: password}}}\n"), "format: password"},
		"another status": {strings.Replace(def(none, fine, ""), `responses: {"200"`, `responses: {default: {headers: {X-Pwd: {}}}, "200"`, 1), "default: header X-Pwd"},
		"a response behind a $ref": {strings.Replace(def(none, fine, "  responses: {R: {headers: {X-Pwd: {}}}}\n"), `responses: {"200"`,
			`responses: {"400": {$ref: "#/components/responses/R"}, "200"`, 1), "400: header X-Pwd"},
		"another media type": {def(none, strings.Replace(fine, "{application/json", "{text/plain: {schema: {writeOnly: true}}, application/json", 1), ""), "text/plain"},

		"in a $ref": {def(none, props("a: {$ref: '#/components/schemas/S'}"), "    S: {properties: {otp: {}}}\n"), "property S.otp"},
		"in items":  {def(none, props("a: {items: {properties: {otp: {}}}}"), ""), ".a.items.otp"},
		"in additionalProperties": {def(none, props("a: {additionalProperties: {properties: {otp: {}}}}"), ""),
			".a.additionalProperties.otp"},
		"in patternProperties":             {def(none, props("a: {patternProperties: {x: {properties: {otp: {}}}}}"), ""), ".otp"},
		"in allOf":                         {def(none, props("a: {allOf: [{properties: {otp: {}}}]}"), ""), ".a.otp"},
		"in anyOf":                         {def(none, props("a: {anyOf: [{properties: {otp: {}}}]}"), ""), ".a.otp"},
		"in oneOf":                         {def(none, props("a: {oneOf: [{properties: {otp: {}}}]}"), ""), ".a.otp"},
		"an exception covers its own only": {def(none, props("secret_ref: {}"), ""), "property .secret_ref"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var doc map[string]any
			if err := yaml.Unmarshal([]byte(tc.doc), &doc); err != nil {
				t.Fatalf("%v in\n%s", err, tc.doc)
			}
			c := credentialCheck{doc: doc, open: []string{"openDoor"}, approved: []string{"openSupport"}, exceptions: map[string]string{"Ref.secret_ref": "a name"}}
			c.run()
			switch {
			case tc.want == "" && len(c.problems) > 0:
				t.Errorf("problems = %q, want none", c.problems)
			case tc.want != "" && (len(c.problems) != 1 || !strings.Contains(c.problems[0], tc.want)):
				t.Errorf("problems = %q, want one with %q", c.problems, tc.want)
			}
		})
	}
}

func TestSecretLikeName(t *testing.T) {
	t.Parallel()
	for _, name := range []string{
		"secret", "clientSecrets", "db-password", "Passwords", "passwd", "PWD", "passphrase", "passcode", "accessToken", "tokens",
		"id_jwt", "JWTValue", "credential", "credentials", "otp", "bearer", "cookie", "cookies", "assertion",
		"api_key", "X-App-Key", "accessKeys", "private_key", "signing_key", "encryptionKey", "client_key", "support_key", "session_keys", "APIKey",
		"magic_link", "invite_url", "invitationCode", "login_link", "signin_url", "reset_code",
		"magicLinks", "invite_urls", "recovery_codes",
		"sign_in_url", "signInLink", "log_in_link", "logInCodes", "activation_link", "recovery_link", "verificationUrl", "one_time_code", "oneTimeLinks",
	} {
		if !secretLikeName(name) {
			t.Errorf("%s isn't taken for a secret", name)
		}
	}
	for _, name := range []string{
		"key", "keys", "key_api", "number_key", "callback_url", "code", "reason_code", "link", "client_id", "secretary",
		"tokenizer", "api_version_key", "url_reset", "keyboard", "ETag",
		"in_url", "check_in_code", "sign_url", "time_code", "zone_time_link", "link_activation", "one_code", "links", "urls", "codes",
	} {
		if secretLikeName(name) {
			t.Errorf("%s is taken for a secret", name)
		}
	}
}
