//go:build integration

// TICK-1462 (ADR-015 D1-D3, D6, D9, D10): the definition store keeps,
// classifies and counts categories, against a real PostgreSQL. No route takes
// them yet, so these call the store.

package server_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/entitytypes"
	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// catDefinition is etDefinition of a type with the selector "category", these
// categories ("" for none), and extra's shared properties (JSON members, each
// followed by a comma).
func catDefinition(t *testing.T, extra, categories string) metadata.Definition {
	t.Helper()
	d := etDefinition(t, "incident", "INC")
	d.Schema = json.RawMessage(strings.Replace(etSchema, `"properties": {`,
		`"properties": {`+extra+`"category": {"type": "string", "enum": ["hardware", "software", "network"]}, `, 1))
	if categories != "" {
		d.Categories = json.RawMessage(categories)
	}
	return d
}

func catItems(s string) string { return `{"format":1,"field":"category","items":{` + s + `}}` }

// catField is categories with one item, hardware, with one field x.
func catField(schema string) string {
	return catItems(`"hardware":{"properties":{"x":` + schema + `}}`)
}

// catProps is n string properties <prefix>00 and up, as JSON members, those
// from..to-1 flagged.
func catProps(prefix string, n, from, to int) string {
	out := make([]string, n)
	for i := range out {
		flag := ""
		if from <= i && i < to {
			flag = `,"x-nava-filterable":true`
		}
		out[i] = fmt.Sprintf(`"%s%02d":{"type":"string"%s}`, prefix, i, flag)
	}
	return strings.Join(out, ",")
}

func (e *etEnv) storeCreate(t *testing.T, tx pgx.Tx, tn etTenant, d metadata.Definition) *entitytypes.Version {
	t.Helper()
	v, err := entitytypes.Store{}.Create(t.Context(), tx, tn.id, entitytypes.NewInput{Name: "Incident", PublishedBy: tn.admin.PrincipalID, Definition: d})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	return v
}

func storePublish(t *testing.T, tx pgx.Tx, tn etTenant, in entitytypes.PublishInput) (*entitytypes.Version, error) {
	t.Helper()
	in.Key, in.PublishedBy = "incident", tn.admin.PrincipalID
	return entitytypes.Store{}.Publish(t.Context(), tx, tn.id, in)
}

// inTenant runs f in a transaction of the tenant, committed.
func (e *etEnv) inTenant(t *testing.T, tn etTenant, f func(tx pgx.Tx)) {
	t.Helper()
	if err := tenancy.InTenantTx(t.Context(), e.pool, tn.id, func(tx pgx.Tx) error { f(tx); return nil }); err != nil {
		t.Fatal(err)
	}
}

// rolledBack runs f in a transaction of tenant A that is then rolled back, so
// many cases share one environment.
func (e *etEnv) rolledBack(t *testing.T, f func(tx pgx.Tx)) {
	t.Helper()
	errAbort := errors.New("abort")
	if err := tenancy.InTenantTx(t.Context(), e.pool, e.a.id, func(tx pgx.Tx) error { f(tx); return errAbort }); !errors.Is(err, errAbort) {
		t.Fatalf("tx = %v, want the abort", err)
	}
}

func txCount(t *testing.T, tx pgx.Tx, sql string) int {
	t.Helper()
	var n int
	if err := tx.QueryRow(t.Context(), sql).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

const (
	countVersions = `SELECT count(*) FROM entity_definition_versions`
	countRegistry = `SELECT count(*) FROM record_index_fields`
)

// ADR-015 D10, not to be cut: two tenants with the same schema and different
// categories are each validated by their own, in both load orders, and one's
// publish changes nothing for the other. Red when compileKey leaves
// Categories out.
func TestCategoriesAreEachTenantsOwn(t *testing.T) {
	for name, aFirst := range map[string]bool{"A loads first": true, "B loads first": false} {
		t.Run(name, func(t *testing.T) {
			e := newETEnv(t)
			// The cache outlives a test: each order has a schema of its own.
			extra := fmt.Sprintf(`"order_%t": {"type": "string"}, `, aFirst)
			aDef := catDefinition(t, extra, catField(`{"type":"string"}`))
			bDef := catDefinition(t, extra, catField(`{"type":"integer"}`))
			// Create compiles past the cache, so the loads below fill it.
			e.inTenant(t, e.a, func(tx pgx.Tx) { e.storeCreate(t, tx, e.a, aDef) })
			e.inTenant(t, e.b, func(tx pgx.Tx) { e.storeCreate(t, tx, e.b, bDef) })

			check := func(tn etTenant, value any, want []metadata.FieldError) {
				t.Helper()
				e.inTenant(t, tn, func(tx pgx.Tx) {
					c, _, err := entitytypes.Store{}.Current(t.Context(), tx, "incident")
					if err != nil {
						t.Fatal(err)
					}
					got := c.Validate(map[string]any{"short_description": "s", "state": "new", "category": "hardware", "x": value})
					if !slices.Equal(got, want) {
						t.Errorf("tenant %s: x = %v gives %v, want %v", tn.id, value, got, want)
					}
				})
			}
			wrongType := []metadata.FieldError{{Path: "/x", Code: "type"}}
			tenants := []func(){
				func() { check(e.a, "a", nil); check(e.a, 1.0, wrongType) },
				func() { check(e.b, 1.0, nil); check(e.b, "a", wrongType) },
			}
			if !aFirst {
				slices.Reverse(tenants)
			}
			for _, f := range tenants {
				f()
			}

			// A publishes: B keeps its version, its categories and its checks.
			current := func(tn etTenant) (v *entitytypes.Version) {
				e.inTenant(t, tn, func(tx pgx.Tx) {
					var err error
					if v, err = (entitytypes.Store{}).GetCurrent(t.Context(), tx, "incident"); err != nil {
						t.Fatal(err)
					}
				})
				return v
			}
			before := current(e.b)
			next := aDef
			next.Categories = json.RawMessage(catItems(`"hardware":{"properties":{"x":{"type":"string"},"y":{"type":"string","x-nava-filterable":true}},"retired":true}`))
			e.inTenant(t, e.a, func(tx pgx.Tx) {
				if _, err := storePublish(t, tx, e.a, entitytypes.PublishInput{Definition: next}); err != nil {
					t.Fatal(err)
				}
			})
			after := current(e.b)
			if after.Version != before.Version || string(after.Categories) != string(before.Categories) {
				t.Errorf("A's publish changed B's type: version %d -> %d, categories %s -> %s", before.Version, after.Version, before.Categories, after.Categories)
			}
			if rows := etRegistry(t, e, e.b.id); len(rows) != 0 {
				t.Errorf("A's publish wrote registry rows for B: %+v", rows)
			}
			check(e.b, 1.0, nil)
			check(e.b, "a", wrongType)
			check(e.a, "a", nil)
		})
	}
}

// The stored bytes are the published ones, with their checksum; a publish that
// omits categories keeps them; the audit entry covers them, and a type that
// has none keeps the hash it had (recomputeContentSHA256, which has no
// categories).
func TestCategoriesAreStoredKeptAndAudited(t *testing.T) {
	e := newETEnv(t)
	const raw = "{ \"format\":1 , \"field\":\"category\",\n \"items\":{\"hardware\":{\"properties\":{\"x\":{\"title\":\"\\u00e9 <b>\"}}}} }"
	e.inTenant(t, e.a, func(tx pgx.Tx) { e.storeCreate(t, tx, e.a, catDefinition(t, "", "")) })
	publish := func(d metadata.Definition, clearCategories bool) *entitytypes.Version {
		t.Helper()
		var v *entitytypes.Version
		e.inTenant(t, e.a, func(tx pgx.Tx) {
			var err error
			if v, err = storePublish(t, tx, e.a, entitytypes.PublishInput{Definition: d, ClearCategories: clearCategories}); err != nil {
				t.Fatal(err)
			}
		})
		return v
	}
	const p = `"p": {"type": "string"}, `
	if v := publish(catDefinition(t, p, ""), true); v.Categories != nil { // version 2: nothing to clear
		t.Errorf("version 2 has categories %s, want none", v.Categories)
	}
	if v := publish(catDefinition(t, p, raw), false); string(v.Categories) != raw {
		t.Errorf("version 3 has categories %s, want the published bytes", v.Categories)
	}
	if v := publish(catDefinition(t, p+`"q": {"type": "string"}, `, ""), false); string(v.Categories) != raw {
		t.Errorf("version 4 has categories %s, want version 3's", v.Categories)
	}

	sum := sha256.Sum256([]byte(raw))
	for n := 1; n <= 4; n++ {
		var text, stored *string
		if err := e.super.QueryRow(t.Context(), `
SELECT categories::text, encode(categories_sha256, 'hex') FROM entity_definition_versions WHERE tenant_id = $1 AND version = $2`,
			e.a.id, n).Scan(&text, &stored); err != nil {
			t.Fatal(err)
		}
		switch {
		case n < 3 && (text != nil || stored != nil):
			t.Errorf("version %d stores categories, want NULL", n)
		case n >= 3 && (text == nil || *text != raw || *stored != hex.EncodeToString(sum[:])):
			t.Errorf("version %d stores other bytes than the published ones", n)
		}
		entry, _ := e.versionEntry(t, n)
		if plain := e.recomputed(t, n); (entry == plain) != (n < 3) {
			t.Errorf("version %d: content_sha256 %s, without categories %s", n, entry, plain)
		}
	}
	_, ops := e.versionEntry(t, 3)
	if !slices.ContainsFunc(ops, func(o etPatchOp) bool {
		return o.Op == "add" && o.Path == "/categories" && strings.Contains(string(o.Value), "hardware")
	}) {
		t.Errorf("the publish entry does not hold the categories: %+v", ops)
	}
}

// A create with categories stores them and audits them.
func TestCreateWithCategories(t *testing.T) {
	e := newETEnv(t)
	cats := catField(`{"type":"string","x-nava-filterable":true}`)
	e.inTenant(t, e.a, func(tx pgx.Tx) {
		if v := e.storeCreate(t, tx, e.a, catDefinition(t, "", cats)); string(v.Categories) != cats {
			t.Errorf("categories = %s", v.Categories)
		}
	})
	if rows := etRegistry(t, e, e.a.id); len(rows) != 1 || rows[0].Key != "x" || rows[0].State != "backfilling" {
		t.Errorf("registry = %+v, want x", rows)
	}
	_, ops := e.versionEntry(t, 1)
	if b, _ := json.Marshal(ops); !strings.Contains(string(b), "categories") {
		t.Errorf("the create entry does not hold the categories: %s", b)
	}
}

// ADR-015 D6, through Store.Publish: a Compatible change publishes a version,
// a Breaking one writes no row.
func TestPublishClassifiesCategories(t *testing.T) {
	e := newETEnv(t)
	const hw = `"hardware":{"properties":{"x":{"type":"string","enum":["a","b"]}},"required":["x"]}`
	const x = "/categories/items/hardware/properties/x"
	base := catDefinition(t, "", catItems(hw))
	with := func(items string) metadata.Definition { return catDefinition(t, "", catItems(items)) }
	const kind = `"kind": {"type": "string", "enum": ["hardware"]}, `
	const y = `"y": {"type": "string"}, `
	for _, c := range []struct {
		name  string
		prev  metadata.Definition
		next  metadata.Definition
		clear bool
		want  string // "" for Compatible
	}{
		{name: "add categories", prev: catDefinition(t, "", ""), next: base},
		{name: "add an item", prev: base, next: with(hw + `,"software":{"properties":{}}`)},
		{name: "add a field", prev: base, next: with(strings.Replace(hw, `"properties":{`, `"properties":{"z":{},`, 1))},
		{name: "make a field optional", prev: base, next: with(strings.Replace(hw, `["x"]`, `[]`, 1))},
		{name: "make a field required", prev: with(strings.Replace(hw, `["x"]`, `[]`, 1)), next: base},
		{name: "retire an item", prev: base, next: with(strings.Replace(hw, `"required"`, `"retired":true,"required"`, 1))},
		{name: "undo retiring", prev: with(strings.Replace(hw, `"required"`, `"retired":true,"required"`, 1)), next: base},
		{name: "widen an enum", prev: base, next: with(strings.Replace(hw, `["a","b"]`, `["a","b","c"]`, 1))},
		{name: "omit categories", prev: base, next: catDefinition(t, "", "")},

		{name: "clear categories", prev: base, next: catDefinition(t, "", ""), clear: true, want: "/categories"},
		{name: "remove an item", prev: with(hw + `,"software":{"properties":{}}`), next: base, want: "/categories/items/software"},
		{name: "remove a field", prev: base, next: with(`"hardware":{"properties":{}}`), want: x},
		{name: "change a type", prev: with(`"hardware":{"properties":{"x":{"type":"string"}}}`), next: with(`"hardware":{"properties":{"x":{"type":"integer"}}}`), want: x + "/type"},
		{name: "narrow an enum", prev: base, next: with(strings.Replace(hw, `["a","b"]`, `["a"]`, 1)), want: x + "/enum"},
		{name: "change the selector", prev: catDefinition(t, kind, catItems(hw)),
			next: catDefinition(t, kind, strings.Replace(catItems(hw), `"field":"category"`, `"field":"kind"`, 1)), want: "/categories/field"},
		{name: "move a shared field into a category", prev: catDefinition(t, y, catItems(hw)),
			next: with(strings.Replace(hw, `"properties":{`, `"properties":{"y":{"type":"string"},`, 1)), want: "/schema/properties/y"},
	} {
		t.Run(c.name, func(t *testing.T) {
			e.rolledBack(t, func(tx pgx.Tx) {
				e.storeCreate(t, tx, e.a, c.prev)
				v, err := storePublish(t, tx, e.a, entitytypes.PublishInput{Definition: c.next, ClearCategories: c.clear})
				if n := txCount(t, tx, countVersions); n != 1 && c.want != "" || n != 2 && c.want == "" {
					t.Errorf("%d versions stored", n)
				}
				if c.want == "" {
					if err != nil || v.Compat != "compatible" {
						t.Fatalf("publish = %+v, %v, want it compatible", v, err)
					}
					return
				}
				if breaking, ok := errors.AsType[*entitytypes.BreakingError](err); !ok || !slices.Equal(breaking.Paths, []string{c.want}) {
					t.Errorf("publish = %v, want it breaking at %s", err, c.want)
				}
			})
		})
	}
}

// ADR-015 D9: shared plus the largest category's searchable fields, counted
// from the new version, at most the type's limit; at most 15 registry rows.
func TestCategoriesSearchQuota(t *testing.T) {
	e := newETEnv(t)
	setLimit(t, e, e.b.id, 10)
	hw := func(n, from, to int) string { return `"hardware":{"properties":{` + catProps("h", n, from, to) + `}}` }
	sw := func(n, from, to int) string { return `"software":{"properties":{` + catProps("s", n, from, to) + `}}` }
	shared := func(n int) string {
		if n == 0 {
			return ""
		}
		return catProps("f", n, 0, n) + ", "
	}
	for _, c := range []struct {
		name     string
		tenant   etTenant
		versions []metadata.Definition // the last is the one tested
		limit    int                   // 0: accepted
		rows     int                   // registry rows after
		path     string                // among the refusal's
	}{
		{name: "five in a category", tenant: e.a, versions: []metadata.Definition{catDefinition(t, "", catItems(hw(5, 0, 5)))}, rows: 5},
		{name: "six in a category", tenant: e.a, versions: []metadata.Definition{catDefinition(t, "", catItems(hw(6, 0, 0))), catDefinition(t, "", catItems(hw(6, 0, 6)))},
			limit: 5, path: "/categories/items/hardware/properties/h05"},
		{name: "five in each of two", tenant: e.a, versions: []metadata.Definition{catDefinition(t, "", catItems(hw(5, 0, 5)+","+sw(5, 0, 5)))}, rows: 10},
		{name: "shared and the largest, five", tenant: e.a, versions: []metadata.Definition{catDefinition(t, shared(2), catItems(hw(3, 0, 3)+","+sw(1, 0, 1)))}, rows: 6},
		{name: "shared and the largest, six", tenant: e.a, versions: []metadata.Definition{catDefinition(t, shared(2), catItems(hw(3, 0, 3))), catDefinition(t, shared(3), catItems(hw(3, 0, 3)))},
			limit: 5, rows: 5, path: "/schema/properties/f02"},
		{name: "a retired category counts", tenant: e.a, versions: []metadata.Definition{catDefinition(t, "", catItems(hw(5, 0, 5))),
			catDefinition(t, "", catItems(`"hardware":{"properties":{`+catProps("h", 6, 0, 6)+`},"retired":true}`))}, limit: 5, rows: 5},
		{name: "a category takes up another's field, over", tenant: e.a, versions: []metadata.Definition{catDefinition(t, "", catItems(hw(1, 0, 1)+","+sw(5, 0, 5))),
			catDefinition(t, "", catItems(hw(1, 0, 1)+`,"software":{"properties":{`+catProps("s", 5, 0, 5)+","+catProps("h", 1, 0, 1)+`}}`))},
			limit: 5, rows: 6, path: "/categories/items/software/properties/h00"},
		{name: "swapped in one publish, the removing row does not count", tenant: e.a, versions: []metadata.Definition{
			catDefinition(t, "", catItems(hw(6, 0, 5))), catDefinition(t, "", catItems(hw(6, 1, 6)))}, rows: 6},
		{name: "fifteen rows, ten removing", tenant: e.a, versions: []metadata.Definition{catDefinition(t, "", catItems(hw(16, 0, 5))),
			catDefinition(t, "", catItems(hw(16, 5, 10))), catDefinition(t, "", catItems(hw(16, 10, 15)))}, rows: 15},
		{name: "sixteen rows, eleven removing", tenant: e.a, versions: []metadata.Definition{catDefinition(t, "", catItems(hw(16, 0, 5))),
			catDefinition(t, "", catItems(hw(16, 5, 10))), catDefinition(t, "", catItems(hw(16, 10, 15))), catDefinition(t, "", catItems(hw(16, 11, 16)))},
			limit: 15, rows: 15, path: "/categories/items/hardware/properties/h15"},
		{name: "ten with approval", tenant: e.b, versions: []metadata.Definition{catDefinition(t, shared(4), catItems(hw(6, 0, 6)))}, rows: 10},
		{name: "eleven with approval", tenant: e.b, versions: []metadata.Definition{catDefinition(t, "", ""), catDefinition(t, shared(4), catItems(hw(7, 0, 7)))},
			limit: 10, path: "/categories/items/hardware/properties/h06"},
	} {
		t.Run(c.name, func(t *testing.T) {
			errAbort := errors.New("abort")
			err := tenancy.InTenantTx(t.Context(), e.pool, c.tenant.id, func(tx pgx.Tx) error {
				e.storeCreate(t, tx, c.tenant, c.versions[0])
				var err error
				for i, d := range c.versions[1:] {
					if _, err = storePublish(t, tx, c.tenant, entitytypes.PublishInput{Definition: d}); err != nil && i != len(c.versions)-2 {
						t.Fatalf("publish of version %d: %v", i+2, err)
					}
				}
				quota, refused := errors.AsType[*entitytypes.IndexQuotaError](err)
				switch {
				case c.limit == 0 && err != nil:
					t.Errorf("refused: %v", err)
				case c.limit != 0 && (!refused || quota.Scope != entitytypes.QuotaPerType || quota.Limit != c.limit || c.path != "" && !slices.Contains(quota.Paths, c.path)):
					t.Errorf("err = %+v, want the type's limit of %d at %s", quota, c.limit, c.path)
				}
				if n := txCount(t, tx, countRegistry); n != c.rows {
					t.Errorf("%d registry rows, want %d", n, c.rows)
				}
				versions := len(c.versions)
				if c.limit != 0 {
					versions--
				}
				if n := txCount(t, tx, countVersions); n != versions {
					t.Errorf("%d versions, want %d", n, versions)
				}
				return errAbort
			})
			if !errors.Is(err, errAbort) {
				t.Fatal(err)
			}
		})
	}
}

// "Re-publish linked types" publishes a version of its own: it keeps the
// categories.
func TestRepublishLinkedKeepsTheCategories(t *testing.T) {
	e := newLinkEnv(t)
	cats := catField(`{"type":"string"}`)
	e.inTenant(t, e.a, func(tx pgx.Tx) { e.storeCreate(t, tx, e.a, catDefinition(t, "", cats)) })
	f := e.createFormat(t, "admin-a", "monthly", linkSlash)
	e.inTenant(t, e.a, func(tx pgx.Tx) {
		if _, err := storePublish(t, tx, e.a, entitytypes.PublishInput{Definition: catDefinition(t, "", ""),
			NumberFormat: entitytypes.NumberFormatChange{Set: true, Ref: &entitytypes.FormatRef{ID: uuid.MustParse(f), Version: 1}}}); err != nil {
			t.Fatal(err)
		}
	})
	e.publishFormat(t, f, 1, linkMonthly)
	got := decodeRepublish(t, e.republish(t, "admin-a", f, 2))
	if len(got.Results) != 1 || got.Results[0].Status != "published" {
		t.Fatalf("republish = %+v", got.Results)
	}
	e.inTenant(t, e.a, func(tx pgx.Tx) {
		if v, err := (entitytypes.Store{}).GetCurrent(t.Context(), tx, "incident"); err != nil || v.Version != 3 || string(v.Categories) != cats {
			t.Errorf("current version = %+v, %v, want version 3 with the categories", v, err)
		}
	})
}
