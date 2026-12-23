package authz_test

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
)

// ADR-015 D7 (TICK-1463): the computed category masks.

// catDef is a type whose selector is "category", with categories hardware
// (model, vendor) and software (release, vendor); title is shared.
func catDef(t *testing.T) *metadata.Compiled {
	t.Helper()
	return compileDef(t, `{"format":1,"field":"category","items":{
  "hardware":{"properties":{"model":{"type":"string"},"vendor":{"type":"string"}}},
  "software":{"properties":{"release":{"type":"integer"},"vendor":{"type":"string"}}}}}`)
}

func compileDef(t *testing.T, categories string) *metadata.Compiled {
	t.Helper()
	schema := `{"$schema":"https://json-schema.org/draft/2020-12/schema","type":"object","additionalProperties":false,
  "required":["title","state"],"properties":{"title":{"type":"string"},"state":{"type":"string","enum":["open","closed"]},
  "cost":{"type":"number"},"category":{"type":"string","enum":["hardware","software"]}}}`
	d := metadata.Definition{Key: "ticket", Schema: json.RawMessage(schema), NumberPrefix: "TKT",
		FixedColumns: map[string]string{"state": metadata.ColumnState},
		States:       metadata.StateModel{Initial: "open", States: []string{"open", "closed"}, Transitions: []metadata.Transition{{From: "open", To: "closed"}}}}
	if categories != "" {
		d.Categories = json.RawMessage(categories)
	}
	c, err := metadata.CompileNew(d)
	if err != nil {
		t.Fatalf("CompileNew: %v", err)
	}
	return c
}

type fakeDefs struct {
	def *metadata.Compiled
	err error
	n   *int
}

func (f fakeDefs) Current(context.Context, pgx.Tx, string) (*metadata.Compiled, int, error) {
	if f.n != nil {
		*f.n++
	}
	return f.def, 1, f.err
}

// deskOnly is a subject naming g3, a group me() is not in.
func deskOnly() authz.Subject { return authz.Subject{Groups: []uuid.UUID{g3()}} }

// mine is a subject naming g1, a group me() is in.
func mine() authz.Subject { return authz.Subject{Groups: []uuid.UUID{g1()}} }

func maskedPol(masks ...authz.Mask) *authz.Policy {
	p := pol(rw("all", everyone()))
	p.Masks = masks
	return p
}

func catACL(t *testing.T, p *authz.Policy) authz.ACL {
	t.Helper()
	return authz.ACL{Policies: fakePolicies{pol: p}, Definitions: fakeDefs{def: catDef(t)}}
}

var allCatFields = []string{"category", "cost", "model", "release", "state", "title", "vendor"} //nolint:gochecknoglobals // read-only fixture

func TestUnreadableFieldsHidesTheCategoryOfAHiddenSelector(t *testing.T) {
	ctx, tx := context.Background(), tenantTx{tenant: tenant().String()}
	shared := maskedPol(authz.Mask{Field: "category", Read: deskOnly(), Write: authz.Subject{Groups: []uuid.UUID{g1(), g3()}}})
	before := slices.Clone(shared.Masks)
	a := catACL(t, shared)

	got, err := a.UnreadableFields(ctx, tx, me(), "ticket", []string{"vendor", "title", "model", "category", "release", "cost", "nope", "model"})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"category", "model", "release", "vendor"}; !slices.Equal(got, want) {
		t.Fatalf("UnreadableFields = %v, want %v (sorted, readable ones left out)", got, want)
	}
	if !reflect.DeepEqual(shared.Masks, before) {
		t.Fatalf("the shared Policy changed: %v, was %v", shared.Masks, before)
	}

	// The desk reads the selector, so every category field.
	desk := identity.Principal{TenantID: tenant(), PrincipalID: other(), Kind: identity.PrincipalKindUser, Groups: []uuid.UUID{g3()}}
	if got, err := a.UnreadableFields(ctx, tx, desk, "ticket", allCatFields); err != nil || len(got) != 0 {
		t.Fatalf("desk: %v %v, want none", got, err)
	}

	// No policy: all of them, sorted.
	none := authz.ACL{Policies: fakePolicies{}, Definitions: fakeDefs{def: catDef(t)}}
	if got, err := none.UnreadableFields(ctx, tx, me(), "ticket", []string{"title", "category"}); err != nil || !slices.Equal(got, []string{"category", "title"}) {
		t.Fatalf("nil policy: %v %v, want all", got, err)
	}

	// Another tenant's principal.
	foreign := me()
	foreign.TenantID = uuid.New()
	if _, err := a.UnreadableFields(ctx, tx, foreign, "ticket", allCatFields); !errors.Is(err, authz.ErrForbidden) {
		t.Fatalf("other tenant: %v, want ErrForbidden", err)
	}
}

// A real mask on a category field still counts (masks AND); a selector the
// caller reads hides nothing more; a type without categories keeps its masks.
func TestComputedMasksAddToRealOnes(t *testing.T) {
	ctx, tx := context.Background(), tenantTx{tenant: tenant().String()}
	a := catACL(t, maskedPol(authz.Mask{Field: "category", Read: mine(), Write: mine()}, authz.Mask{Field: "model", Read: deskOnly(), Write: deskOnly()}))
	if got, _ := a.UnreadableFields(ctx, tx, me(), "ticket", allCatFields); !slices.Equal(got, []string{"model"}) {
		t.Fatalf("readable selector: %v, want only the really masked model", got)
	}

	plain := authz.ACL{Policies: fakePolicies{pol: maskedPol(authz.Mask{Field: "category", Read: deskOnly(), Write: deskOnly()})},
		Definitions: fakeDefs{def: compileDef(t, "")}}
	if got, _ := plain.UnreadableFields(ctx, tx, me(), "ticket", allCatFields); !slices.Equal(got, []string{"category"}) {
		t.Fatalf("no categories: %v, want only category, as before", got)
	}
}

// A user who may not read the selector may write neither it (even where the
// mask's Write names them) nor any category field; shared fields stay open.
func TestCanWriteFieldsRefusesTheHiddenCategory(t *testing.T) {
	ctx, tx := context.Background(), tenantTx{tenant: tenant().String()}
	a := catACL(t, maskedPol(authz.Mask{Field: "category", Read: deskOnly(), Write: authz.Subject{Groups: []uuid.UUID{g1(), g3()}}}))
	for name, c := range map[string]struct {
		after, patch map[string]any
		want         []string
	}{
		"create with selector":           {map[string]any{"title": "t", "category": "hardware"}, nil, []string{"category"}},
		"create with a category field":   {map[string]any{"title": "t", "model": "m"}, nil, []string{"model"}},
		"create with a null field":       {map[string]any{"title": "t", "vendor": nil}, nil, []string{"vendor"}},
		"patch with an equal value":      {map[string]any{"title": "t", "category": "hardware", "model": "m"}, map[string]any{"model": "m"}, []string{"model"}},
		"patch with the stored selector": {map[string]any{"title": "t", "category": "hardware", "model": "m"}, map[string]any{"category": "hardware"}, []string{"category"}},
	} {
		before := map[string]any(nil)
		if c.patch != nil {
			before = map[string]any{"title": "t", "category": "hardware", "model": "m"}
		}
		var nw *authz.ErrFieldNotWritable
		err := a.CanWriteFields(ctx, tx, me(), "ticket", before, c.after, c.patch)
		if !errors.As(err, &nw) || !slices.Equal(nw.Fields, c.want) {
			t.Errorf("%s: %v, want not writable %v", name, err, c.want)
		}
	}
	if err := a.CanWriteFields(ctx, tx, me(), "ticket", nil, map[string]any{"title": "t", "cost": 1}, nil); err != nil {
		t.Fatalf("shared fields only: %v", err)
	}
}

// Every read path fails, and none returns data, when the definition cannot
// be read; a principal who reads every field needs no definition read.
func TestHiddenCategoryFailsClosedWithoutTheDefinition(t *testing.T) {
	ctx, tx := context.Background(), tenantTx{tenant: tenant().String()}
	boom := errors.New("boom")
	pol := maskedPol(authz.Mask{Field: "category", Read: deskOnly(), Write: deskOnly()})
	row := authz.Row{ID: uuid.New(), State: "open"}
	for name, a := range map[string]authz.ACL{
		"read error":  {Policies: fakePolicies{pol: pol}, Definitions: fakeDefs{err: boom}},
		"nil reader":  {Policies: fakePolicies{pol: pol}},
		"nil compile": {Policies: fakePolicies{pol: pol}, Definitions: fakeDefs{}},
	} {
		if err := a.CanRead(ctx, tx, me(), "ticket", row); err == nil || errors.Is(err, authz.ErrNotVisible) {
			t.Errorf("%s CanRead: %v, want an error", name, err)
		}
		if p, err := a.Policy(ctx, tx, me(), "ticket"); err == nil || p != nil {
			t.Errorf("%s Policy: %v %v, want an error and no policy", name, p, err)
		}
		if f, err := a.UnreadableFields(ctx, tx, me(), "ticket", allCatFields); err == nil || f != nil {
			t.Errorf("%s UnreadableFields: %v %v, want an error", name, f, err)
		}
		if err := a.CanWriteFields(ctx, tx, me(), "ticket", nil, map[string]any{"title": "t"}, nil); err == nil {
			t.Errorf("%s CanWriteFields: nil, want an error", name)
		}
	}
	n := 0
	open := authz.ACL{Policies: fakePolicies{pol: maskedPol(authz.Mask{Field: "category", Read: mine(), Write: mine()})}, Definitions: fakeDefs{err: boom, n: &n}}
	if err := open.CanRead(ctx, tx, me(), "ticket", row); err != nil || n != 0 {
		t.Fatalf("a principal reading every field: %v after %d definition reads, want nil after 0", err, n)
	}
}

// The explainer's form: the target's masked fields include the category
// fields, except those the asking admin cannot read. The input is unchanged.
func TestCategoryMasksForTheExplainer(t *testing.T) {
	ctx, tx := context.Background(), tenantTx{tenant: tenant().String()}
	adminGroup := uuid.New()
	admin := identity.Principal{TenantID: tenant(), PrincipalID: uuid.New(), Kind: identity.PrincipalKindUser, Groups: []uuid.UUID{adminGroup}}
	both := authz.Subject{Groups: []uuid.UUID{g3(), adminGroup}}
	shared := maskedPol(authz.Mask{Field: "category", Read: both, Write: both})
	got, err := authz.CategoryMasks(ctx, tx, fakeDefs{def: catDef(t)}, shared, "ticket")
	if err != nil {
		t.Fatal(err)
	}
	if len(shared.Masks) != 1 {
		t.Fatalf("CategoryMasks changed its input: %v", shared.Masks)
	}
	row := authz.Row{ID: uuid.New(), State: "open"}
	if ex := authz.Explain(got, admin, me(), row); !slices.Equal(ex.MaskedFields, []string{"category", "model", "release", "vendor"}) {
		t.Fatalf("admin reading the selector: masked %v, want the selector and every category field", ex.MaskedFields)
	}
	blind := identity.Principal{TenantID: tenant(), PrincipalID: uuid.New(), Kind: identity.PrincipalKindUser}
	if ex := authz.Explain(got, blind, me(), row); len(ex.MaskedFields) != 0 {
		t.Fatalf("admin not reading the selector: masked %v, want none listed", ex.MaskedFields)
	}
	if _, err := authz.CategoryMasks(ctx, tx, fakeDefs{err: errors.New("boom")}, shared, "ticket"); err == nil {
		t.Fatal("CategoryMasks with an unreadable definition: nil, want an error")
	}
}
