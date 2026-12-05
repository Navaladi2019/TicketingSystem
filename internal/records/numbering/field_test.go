package numbering_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Navaladi2019/TicketingSystem/internal/records/numbering"
)

// Field tokens (ADR-005 §3.1 {field:<key>}, §3.4, §3.5 as amended by E2,
// §4.3; TICK-680, P6-14).

// branches is the mapping of the ADR-005 §3.1 example's branch property.
func branches() map[string]string {
	return map[string]string{"bangalore": "BLR", "chennai": "MAA", "mumbai": "BOM"}
}

func mustCompileFields(t testing.TB, template string, overflow numbering.Overflow, fields map[string]map[string]string) numbering.Compiled {
	t.Helper()
	c, err := numbering.CompileFormat(numbering.Format{Template: template, Overflow: overflow, Fields: fields})
	if err != nil {
		t.Fatalf("CompileFormat(%q, %s): %v", template, overflow, err)
	}
	return c
}

func mustBind(t testing.TB, c numbering.Compiled, data map[string]any) numbering.Compiled {
	t.Helper()
	b, err := c.Bind(data)
	if err != nil {
		t.Fatalf("Bind(%v): %v", data, err)
	}
	return b
}

// The ADR-005 §3.1 example: BRANCH_yy__MM_ under VISA, branch bangalore,
// counter value 1, in November 2026.
func TestFieldTokenADRExample(t *testing.T) {
	const template = "{prefix}/{field:branch}/{yy}/{seq:2}/{MM}"
	c := mustCompileFields(t, template, numbering.Refuse, map[string]map[string]string{"branch": branches()})
	if want := []string{"{field:branch}", "{yy}", "{MM}"}; !slices.Equal(c.ScopeParts, want) {
		t.Errorf("ScopeParts = %v, want %v", c.ScopeParts, want)
	}
	b := mustBind(t, withEpoch(c, 1), map[string]any{"branch": "bangalore", "title": "x"})
	if got, err := b.RenderAt("VISA", nov11(), 1); err != nil || got != "VISA/BLR/26/01/11" {
		t.Errorf("RenderAt = %q, %v; want VISA/BLR/26/01/11", got, err)
	}
	if got, err := b.RenderParts("VISA", "2611", 1); err != nil || got != "VISA/BLR/26/01/11" {
		t.Errorf("RenderParts = %q, %v; want VISA/BLR/26/01/11", got, err)
	}
	s, err := b.Scope()
	if err != nil {
		t.Fatal(err)
	}
	if s.KeyPrefix != "e1|d:" || s.KeySuffix != "|f:BLR" || !slices.Equal(s.Patterns, []string{"YY", "MM"}) || s.PeriodUnit != "month" {
		t.Errorf("Scope = %+v, want e1|d: … |f:BLR, [YY MM], month", s)
	}
	if k, err := b.ScopeKeyAt("2611"); err != nil || k != "e1|d:2611|f:BLR" {
		t.Errorf("ScopeKeyAt = %q, %v; want e1|d:2611|f:BLR", k, err)
	}
	if part, err := b.DatePartOf("e1|d:2611|f:BLR"); err != nil || part != "2611" {
		t.Errorf("DatePartOf = %q, %v; want 2611", part, err)
	}
	// A key of another branch, or with no branch, is not this create's.
	for _, bad := range []string{"e1|d:2611|f:MAA", "e1|d:2611", "e1|d:2611|f:BLR|f:BLR", "e1|d:2611|f:"} {
		if _, err := b.DatePartOf(bad); err == nil {
			t.Errorf("DatePartOf(%q): no error, want one", bad)
		}
	}
	// The same epoch, another branch: another counter.
	m := mustBind(t, withEpoch(c, 1), map[string]any{"branch": "chennai"})
	if k, _ := m.ScopeKeyAt("2611"); k != "e1|d:2611|f:MAA" {
		t.Errorf("chennai ScopeKeyAt = %q, want e1|d:2611|f:MAA", k)
	}
	// The mapping is not part of the compiled identity (ADR-005 §3.3: the
	// epoch is the template's): a new branch, a changed or a dropped code
	// keeps the hash, so the epoch and its counters (TICK-680 review).
	for name, change := range map[string]func(m map[string]string){
		"added":   func(m map[string]string) { m["hyderabad"] = "HYD" },
		"changed": func(m map[string]string) { m["bangalore"] = "BNG" },
		"dropped": func(m map[string]string) { delete(m, "mumbai") },
	} {
		other := branches()
		change(other)
		d := mustCompileFields(t, template, numbering.Refuse, map[string]map[string]string{"branch": other})
		if d.CompiledSHA256 != c.CompiledSHA256 {
			t.Errorf("a mapping with a code %s changed the compiled hash", name)
		}
	}
}

// A field-only scope has no period: its row is never purged (§4.3).
func TestFieldOnlyScope(t *testing.T) {
	c := mustCompileFields(t, "{prefix}-{field:branch}-{seq:4}", numbering.Grow, map[string]map[string]string{"branch": branches()})
	b := mustBind(t, withEpoch(c, 3), map[string]any{"branch": "mumbai"})
	s, err := b.Scope()
	if err != nil {
		t.Fatal(err)
	}
	if s.KeyPrefix != "e3" || s.KeySuffix != "|f:BOM" || s.Dated() || s.PeriodUnit != "" {
		t.Errorf("Scope = %+v, want e3 … |f:BOM, no date, no period", s)
	}
	if k, err := b.ScopeKeyAt(""); err != nil || k != "e3|f:BOM" {
		t.Errorf("ScopeKeyAt = %q, %v; want e3|f:BOM", k, err)
	}
	if got, err := b.Render("INC", 12345); err != nil || got != "INC-BOM-12345" {
		t.Errorf("Render = %q, %v; want INC-BOM-12345", got, err)
	}
}

// A format with field tokens needs the record's codes: unbound, it neither
// scopes nor renders; Bind refuses a record whose value has no code.
func TestFieldTokenNeedsBind(t *testing.T) {
	c := withEpoch(mustCompileFields(t, "{prefix}-{field:branch}-{seq:4}", numbering.Refuse, map[string]map[string]string{"branch": branches()}), 1)
	if _, err := c.Scope(); err == nil {
		t.Error("Scope unbound: no error, want one")
	}
	if _, err := c.Render("INC", 1); err == nil {
		t.Error("Render unbound: no error, want one")
	}
	if _, _, err := c.SQL("$1", "$2", "", nil); err == nil {
		t.Error("SQL unbound: no error, want one")
	}
	if _, err := c.ScopeKeyAt(""); err == nil {
		t.Error("ScopeKeyAt unbound: no error, want one")
	}
	for _, data := range []map[string]any{nil, {}, {"branch": "delhi"}, {"branch": 1}, {"branch": nil}, {"branch": "BLR"}} {
		_, err := c.Bind(data)
		if !errors.Is(err, numbering.ErrFieldUnmapped) {
			t.Errorf("Bind(%v) = %v, want ErrFieldUnmapped", data, err)
		}
		if err != nil && strings.Contains(err.Error(), "delhi") {
			t.Errorf("Bind error echoes the value: %v", err)
		}
	}
	// A format without field tokens binds to itself.
	plain := withEpoch(mustCompile(t, "{prefix}-{seq:4}", numbering.Grow), 2)
	if b, err := plain.Bind(map[string]any{"branch": "x"}); err != nil || b.CompiledSHA256 != plain.CompiledSHA256 {
		t.Errorf("Bind of a field-free format = %+v, %v", b, err)
	}
}

// The codes are bound as SQL parameters, never pasted into the statement.
func TestSQLBindsFieldCodes(t *testing.T) {
	c := withEpoch(mustCompileFields(t, "{prefix}/{field:branch}/{seq:3}", numbering.Refuse, map[string]map[string]string{"branch": branches()}), 1)
	b := mustBind(t, c, map[string]any{"branch": "bangalore"})
	sql, args, err := b.SQL("$1::text", "$2", "", []any{"p", "v"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(sql, "BLR") || !slices.Contains(args, any("BLR")) {
		t.Errorf("SQL = %s, args %v: the code must be a parameter", sql, args)
	}
}

func TestFieldTokenCompileRefuses(t *testing.T) {
	br := map[string]map[string]string{"br": {"a": "X", "b": "Y"}}
	two := map[string]map[string]string{"br": {"a": "X"}, "dp": {"p": "A"}}
	for _, tc := range []struct {
		name     string
		template string
		overflow numbering.Overflow
		fields   map[string]map[string]string
		code     string
		field    string
		pos      int
	}{
		// §3.1: letters right after {prefix}.
		{"after prefix", "{prefix}{field:br}{seq:3}", numbering.Refuse, br, numbering.CodePrefixRequired, "template", 8},
		// §3.5 (E2): a field code is variable width and can render digits.
		{"grow before seq", "{prefix}-{field:br}{seq:3}", numbering.Grow, br, numbering.CodeInvalid, "overflow", 9},
		{"grow after seq", "{prefix}-{seq:3}{field:br}", numbering.Grow, br, numbering.CodeInvalid, "overflow", 9},
		{"grow code literal", "{prefix}-{field:br}X-{seq:3}", numbering.Grow, br, numbering.CodeInvalid, "overflow", 9},
		{"grow code digit literal", "{prefix}-{field:br}2-{seq:3}", numbering.Grow, br, numbering.CodeInvalid, "overflow", 9},
		{"grow code date", "{prefix}-{field:br}{yy}-{seq:3}", numbering.Grow, br, numbering.CodeInvalid, "overflow", 9},
		// Two field tokens run together: codes split two ways.
		{"adjacent fields", "{prefix}-{field:br}{field:dp}-{seq:3}", numbering.Refuse, two, numbering.CodeInvalid, "template", 19},
		{"fields across a date", "{prefix}-{field:br}{yy}{field:dp}-{seq:3}", numbering.Refuse, two, numbering.CodeInvalid, "template", 23},
		{"fields across a code literal", "{prefix}-{field:br}A1{field:dp}-{seq:3}", numbering.Refuse, two, numbering.CodeInvalid, "template", 21},
		{"repeated field", "{prefix}-{field:br}-{field:br}-{seq:3}", numbering.Refuse, br, numbering.CodeInvalid, "template", 20},
		// The key grammar is the property key's.
		{"bad key", "{prefix}-{field:Br}-{seq:3}", numbering.Refuse, br, numbering.CodeInvalid, "template", 9},
		{"empty key", "{prefix}-{field:}-{seq:3}", numbering.Refuse, br, numbering.CodeInvalid, "template", 9},
		{"one letter key", "{prefix}-{field:b}-{seq:3}", numbering.Refuse, map[string]map[string]string{"b": {"a": "X"}}, numbering.CodeInvalid, "template", 9},
		// Every token has a mapping, and every mapping a token.
		{"no mapping", "{prefix}-{field:br}-{seq:3}", numbering.Refuse, nil, numbering.CodeInvalid, "template", 9},
		{"mapping without token", "{prefix}-{field:br}-{seq:3}", numbering.Refuse, two, numbering.CodeInvalid, "/fields/dp", -1},
		{"empty mapping", "{prefix}-{field:br}-{seq:3}", numbering.Refuse, map[string]map[string]string{"br": {}}, numbering.CodeInvalid, "/fields/br", -1},
		{"lower-case code", "{prefix}-{field:br}-{seq:3}", numbering.Refuse, map[string]map[string]string{"br": {"a": "blr"}}, numbering.CodeInvalid, "/fields/br", -1},
		{"long code", "{prefix}-{field:br}-{seq:3}", numbering.Refuse, map[string]map[string]string{"br": {"a": "ABCDEFGHIJK"}}, numbering.CodeInvalid, "/fields/br", -1},
		{"empty code", "{prefix}-{field:br}-{seq:3}", numbering.Refuse, map[string]map[string]string{"br": {"a": ""}}, numbering.CodeInvalid, "/fields/br", -1},
		{"code with separator", "{prefix}-{field:br}-{seq:3}", numbering.Refuse, map[string]map[string]string{"br": {"a": "B-1"}}, numbering.CodeInvalid, "/fields/br", -1},
		{"fields with no field token", "{prefix}-{seq:3}", numbering.Refuse, br, numbering.CodeInvalid, "/fields/br", -1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := numbering.CompileFormat(numbering.Format{Template: tc.template, Overflow: tc.overflow, Fields: tc.fields})
			wantFormatError(t, err, tc.code, tc.field, tc.pos)
		})
	}
}

// What grow still allows with a field: a separator after the code, or the
// code ending the number.
func TestFieldTokenGrowAccepts(t *testing.T) {
	br := map[string]map[string]string{"br": {"a": "X1"}}
	for _, template := range []string{
		"{prefix}-{field:br}-{seq:3}",
		"{prefix}-{field:br}/{yy}-{seq:3}",
		"{prefix}-{seq:3}-{field:br}",
		"{prefix}/{field:br}_{seq:3}.{field:dp}",
	} {
		fields := br
		if strings.Contains(template, "dp") {
			fields = map[string]map[string]string{"br": {"a": "X1"}, "dp": {"p": "7"}}
		}
		mustCompileFields(t, template, numbering.Grow, fields)
	}
}

// §4.3: the product of the field tokens' code counts is at most 1,000.
// Values that share a code share a counter, so codes are what count.
func TestFieldCardinalityCap(t *testing.T) {
	codes := func(n int, prefix string) map[string]string {
		m := map[string]string{}
		for i := range n {
			m[prefix+strings.Repeat("v", 1)+itoa(i)] = prefix + itoa(i)
		}
		return m
	}
	const template = "{prefix}-{field:aa}-{field:bb}-{seq:3}"
	mustCompileFields(t, template, numbering.Refuse, map[string]map[string]string{"aa": codes(40, "A"), "bb": codes(25, "B")})
	_, err := numbering.CompileFormat(numbering.Format{Template: template, Overflow: numbering.Refuse,
		Fields: map[string]map[string]string{"aa": codes(40, "A"), "bb": codes(26, "B")}})
	wantFormatError(t, err, numbering.CodeInvalid, "fields", -1)
	var fe *numbering.FormatError
	if errors.As(err, &fe) && fe.Rule != numbering.RuleCardinality {
		t.Errorf("Rule = %q, want %q", fe.Rule, numbering.RuleCardinality)
	}
	// 2,000 values on one code are one counter.
	same := map[string]string{}
	for i := range 2000 {
		same["v"+itoa(i)] = "ONE"
	}
	mustCompileFields(t, "{prefix}-{field:aa}-{seq:3}", numbering.Refuse, map[string]map[string]string{"aa": same})
}

func itoa(i int) string {
	const digits = "0123456789"
	if i < 10 {
		return digits[i : i+1]
	}
	return itoa(i/10) + digits[i%10:i%10+1]
}

func TestParseFormatFields(t *testing.T) {
	c, err := numbering.ParseFormat([]byte(`{"template":"{prefix}/{field:branch}/{yy}/{seq:2}/{MM}","overflow":"refuse",
		"fields":{"branch":{"bangalore":"BLR","chennai":"MAA"}}}`))
	if err != nil {
		t.Fatal(err)
	}
	if c.Fields["branch"]["chennai"] != "MAA" {
		t.Errorf("Fields = %v", c.Fields)
	}
	for doc, field := range map[string]string{
		`{"template":"{prefix}-{field:br}-{seq:2}","overflow":"refuse","fields":{"br":{"a":"blr"}}}`:              "/fields/br/a",
		`{"template":"{prefix}-{field:br}-{seq:2}","overflow":"refuse","fields":{"br":{}}}`:                       "/fields/br",
		`{"template":"{prefix}-{field:br}-{seq:2}","overflow":"refuse","fields":{"Br":{"a":"X"}}}`:                "/fields",
		`{"template":"{prefix}-{field:br}-{seq:2}","overflow":"refuse","fields":{"br":{"a":1}}}`:                  "/fields/br/a",
		`{"template":"{prefix}-{field:br}-{seq:2}","overflow":"refuse","fields":[]}`:                              "/fields",
		`{"template":"{prefix}-{field:br}-{seq:2}","overflow":"refuse"}`:                                          "template",
		`{"template":"{prefix}-{field:br}-{seq:2}","overflow":"refuse","fields":{"br":{"a":"X"},"cc":{"b":"Y"}}}`: "/fields/cc",
	} {
		_, err := numbering.ParseFormat([]byte(doc))
		var fe *numbering.FormatError
		if !errors.As(err, &fe) || fe.Field != field {
			t.Errorf("ParseFormat(%s) = %v, want a FormatError on %s", doc, err, field)
		}
	}
}

// A snapshot whose mapping was edited after compile fails its own check.
func TestFieldSnapshotTamperRefused(t *testing.T) {
	c := withEpoch(mustCompileFields(t, "{prefix}-{field:branch}-{seq:4}", numbering.Refuse, map[string]map[string]string{"branch": branches()}), 1)
	// The hash leaves the mapping out, so check refuses a tampered mapping
	// through compileFields: a code outside the grammar, an empty mapping,
	// or a mapping that no longer matches the field tokens.
	for name, fields := range map[string]map[string]map[string]string{
		"quote in a code":   {"branch": {"bangalore": "X'Y", "chennai": "MAA", "mumbai": "BOM"}},
		"lower-case code":   {"branch": {"bangalore": "blr"}},
		"long code":         {"branch": {"bangalore": "ABCDEFGHIJK"}},
		"empty mapping":     {"branch": {}},
		"no mapping":        nil,
		"another field key": {"region": {"south": "S"}},
	} {
		bad := c
		bad.Fields = fields
		if _, err := bad.Bind(map[string]any{"branch": "bangalore"}); !errors.Is(err, numbering.ErrInvalidCompiled) {
			t.Errorf("%s: Bind = %v, want ErrInvalidCompiled", name, err)
		}
		if _, err := bad.LiteralHead("INC"); !errors.Is(err, numbering.ErrInvalidCompiled) {
			t.Errorf("%s: LiteralHead = %v, want ErrInvalidCompiled", name, err)
		}
	}
}

// N1 (Technical Architect, P6-03 review): the head check reads the next
// token's character set; a field code can start with a letter.
func TestHeadOfNextCharacterSet(t *testing.T) {
	f := mustCompileFields(t, "{prefix}-{field:br}{seq:3}", numbering.Refuse, map[string]map[string]string{"br": {"a": "X"}})
	h, err := f.HeadOf("INC")
	if err != nil || h.Text != "INC-" || h.Next != numbering.NextCode {
		t.Errorf("HeadOf(field) = %+v, %v; want INC- then a code", h, err)
	}
	d := mustCompile(t, "{prefix}-{yyyy}{seq:3}", numbering.Refuse)
	if h, err := d.HeadOf("INC"); err != nil || h.Text != "INC-" || h.Next != numbering.NextDigit {
		t.Errorf("HeadOf(date) = %+v, %v; want INC- then a digit", h, err)
	}
	_ = time.UTC
}

// TICK-680, CI run 47099100902: the pointer a refused document reports does
// not depend on map order. A bad field key is /fields on every run, and a
// document with several schema errors reports its most specific one: the
// deepest pointer, then the smallest. Each case runs many times, because the
// validator collects sibling errors in map order.
func TestParseFormatPointerIsDeterministic(t *testing.T) {
	for doc, want := range map[string]string{
		`{"template":"{prefix}-{field:br}-{seq:2}","overflow":"refuse","fields":{"Br":{"a":"X"}}}`:                      "/fields",
		`{"template":"{prefix}-{field:br}-{seq:2}","overflow":"refuse","fields":{"br":{"a":"X"},"Zz":{"b":"Y"}}}`:       "/fields",
		`{"template":"{prefix}-{field:br}-{seq:2}","overflow":"refuse","fields":{"br":{"":"X"}}}`:                       "/fields/br",
		`{"template":"{prefix}-{field:br}-{seq:2}","overflow":"wrap","fields":{"br":{"b":"y","a":"x"}}}`:                "/fields/br/a",
		`{"template":"{prefix}-{field:br}-{seq:2}","overflow":"wrap","fields":{"br":{"a":"X"}},"time_zone":"1/x"}`:      "/overflow",
		`{"template":"{prefix} {seq:2}","overflow":"wrap","time_zone":"1/x","zz":1,"aa":2}`:                             "/aa",
		`{"template":"{prefix}-{field:br}-{seq:2}","overflow":"refuse","fields":{"br":{"a":"x"},"cc":{"a":1,"b":"q"}}}`: "/fields/br/a",
	} {
		for range 200 {
			_, err := numbering.ParseFormat([]byte(doc))
			var fe *numbering.FormatError
			if !errors.As(err, &fe) || fe.Field != want {
				t.Fatalf("ParseFormat(%s) = %v, want a FormatError on %s", doc, err, want)
			}
		}
	}
}
