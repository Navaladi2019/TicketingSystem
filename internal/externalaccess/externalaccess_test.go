package externalaccess_test

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/externalaccess"
	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
)

// compiled builds a type whose schema has the given properties (JSON members)
// and fixed columns.
func compiled(t *testing.T, props string, fixed map[string]string) *metadata.Compiled {
	t.Helper()
	c, err := metadata.CompileNew(metadata.Definition{
		Key: "ticket", NumberPrefix: "TKT", NumberingMode: metadata.NumberingGaps,
		Schema:       json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{` + props + `}}`),
		FixedColumns: fixed,
		States:       metadata.StateModel{Initial: "new", States: []string{"new"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

const props = `"state":{"type":"string","enum":["new"]},
"requester":{"type":"string","format":"uuid"},
"serial":{"type":"string","x-nava-unique":true},
"asset":{"type":"string","x-nava-unique":true},
"note":{"type":"string"}`

func withRequester() map[string]string {
	return map[string]string{"state": "state", "requester": "requester_id"}
}

func settings(t *testing.T, doc string) externalaccess.Settings {
	t.Helper()
	s, err := externalaccess.ParseSettings([]byte(doc))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func codes(v []externalaccess.Violation) []string {
	var out []string
	for _, x := range v {
		out = append(out, x.Code+":"+x.Field)
	}
	return out
}

// CI-X13 (publish part): unique and writable is refused, per property.
func TestUniqueAndWritableIsRefused(t *testing.T) {
	t.Parallel()
	s := settings(t, `{"enabled":true,"types":{"ticket":{"read":["serial","note"],"write":["serial","asset","note"]}}}`)
	got := codes(externalaccess.Check(s, "ticket", compiled(t, props, withRequester())))
	want := []string{"external_unique_field:asset", "external_unique_field:serial"}
	if !slices.Equal(got, want) {
		t.Fatalf("violations = %v, want %v", got, want)
	}
}

// Unique and only readable, or the type not exposed: allowed.
func TestUniqueReadableOnlyOrNotExposedIsAllowed(t *testing.T) {
	t.Parallel()
	c := compiled(t, props, withRequester())
	for name, doc := range map[string]string{
		"read only":       `{"enabled":true,"types":{"ticket":{"read":["serial"],"write":["note"]}}}`,
		"other type only": `{"enabled":true,"types":{"other":{"read":[],"write":["serial"]}}}`,
		"no types":        `{"enabled":true,"types":{}}`,
		"empty doc":       `{}`,
	} {
		if v := externalaccess.Check(settings(t, doc), "ticket", c); len(v) != 0 {
			t.Errorf("%s: violations = %v, want none", name, codes(v))
		}
	}
	if v := externalaccess.Check(externalaccess.Settings{}, "ticket", c); len(v) != 0 {
		t.Errorf("zero settings: violations = %v", codes(v))
	}
}

// It applies while outside access is switched off.
func TestAppliesWhileAccessIsOff(t *testing.T) {
	t.Parallel()
	s := settings(t, `{"enabled":false,"types":{"ticket":{"read":[],"write":["serial"]}}}`)
	got := codes(externalaccess.Check(s, "ticket", compiled(t, props, withRequester())))
	if !slices.Equal(got, []string{"external_unique_field:serial"}) {
		t.Fatalf("violations = %v", got)
	}
}

// E1-6: a listed type needs a requester column; an unlisted one does not.
func TestListedTypeNeedsARequesterColumn(t *testing.T) {
	t.Parallel()
	noReq := compiled(t, props, map[string]string{"state": "state"})
	listed := settings(t, `{"enabled":false,"types":{"ticket":{"read":["note"],"write":["note"]}}}`)
	got := codes(externalaccess.Check(listed, "ticket", noReq))
	if !slices.Equal(got, []string{"external_requester_missing:"}) {
		t.Fatalf("listed, no requester: violations = %v", got)
	}
	if v := externalaccess.Check(listed, "ticket", compiled(t, props, withRequester())); len(v) != 0 {
		t.Errorf("listed, with requester: %v", codes(v))
	}
	unlisted := settings(t, `{"enabled":true,"types":{"other":{"read":[],"write":[]}}}`)
	if v := externalaccess.Check(unlisted, "ticket", noReq); len(v) != 0 {
		t.Errorf("unlisted: %v", codes(v))
	}
}

func TestParseSettingsRefusesBadDocs(t *testing.T) {
	t.Parallel()
	for _, doc := range []string{`[]`, `null`, `{"types":[]}`, `{"types":{"t":{"write":"x"}}}`, `{`} {
		if _, err := externalaccess.ParseSettings([]byte(doc)); err == nil {
			t.Errorf("ParseSettings(%s) = nil error", doc)
		}
	}
	if _, err := externalaccess.ParseSettings(nil); err != nil {
		t.Errorf("ParseSettings(nil) = %v, want no settings", err)
	}
}

// S70 adds keys to the document; the publish check reads only what it needs.
func TestParseSettingsIgnoresKeysItDoesNotRead(t *testing.T) {
	t.Parallel()
	s := settings(t, `{"enabled":true,"methods":{"code":true},"types":{"ticket":{"read":["a"],"write":["b"],"later":1}}}`)
	if !s.Enabled || !slices.Equal(s.Types["ticket"].Write, []string{"b"}) {
		t.Fatalf("settings = %+v", s)
	}
}
