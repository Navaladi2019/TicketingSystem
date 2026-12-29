package generic_test

import (
	"strings"
	"testing"
	"time"

	"github.com/Navaladi2019/TicketingSystem/internal/adapter/webhook"
	"github.com/Navaladi2019/TicketingSystem/internal/adapter/webhook/generic"
)

func TestDeclaration(t *testing.T) {
	var a generic.V1
	d := a.Descriptor()
	if d.Key != "webhook.generic" || d.Version != 1 || d.DefaultEnabled || d.Deprecated ||
		d.Name != "Webhook" || d.Description != "Receives signed messages from another system." {
		t.Errorf("descriptor = %+v", d)
	}
	if s := a.Schemes(); len(s) != 2 || s[0] != webhook.SchemeHMACSHA256 || s[1] != webhook.SchemeMTLSPinned {
		t.Errorf("schemes = %v", s)
	}
	if a.Window() != 0 || a.RetryHorizon() != 7*24*time.Hour || a.DiscriminatorClaim() != "" || a.DoorbellOnly() {
		t.Error("window, retry horizon, discriminator or doorbell-only differs from contract C5")
	}
	for name, f := range map[string]func(string) (string, bool){
		"issuer": a.CanonicalIssuer, "audience": a.CanonicalAudience, "discriminator": a.CanonicalDiscriminator,
	} {
		if got, ok := f("x"); ok || got != "" {
			t.Errorf("canonical %s = %q, %v; want none without provider-jwt", name, got, ok)
		}
	}
}

func TestParseRefuses(t *testing.T) {
	const ts, data = `"timestamp":"2026-12-26T08:00:00Z"`, `"data":{}`
	for name, body := range map[string]string{
		"null":                    `null`,
		"array":                   `[]`,
		"two documents":           `{"type":"a",` + ts + `,` + data + `}{}`,
		"no type":                 `{` + ts + `,` + data + `}`,
		"empty type":              `{"type":"",` + ts + `,` + data + `}`,
		"null type":               `{"type":null,` + ts + `,` + data + `}`,
		"numeric type":            `{"type":1,` + ts + `,` + data + `}`,
		"type in capitals":        `{"TYPE":"a",` + ts + `,` + data + `}`,
		"no timestamp":            `{"type":"a",` + data + `}`,
		"null timestamp":          `{"type":"a","timestamp":null,` + data + `}`,
		"numeric timestamp":       `{"type":"a","timestamp":1766736000,` + data + `}`,
		"timestamp without zone":  `{"type":"a","timestamp":"2026-12-26T08:00:00",` + data + `}`,
		"timestamp, short hour":   `{"type":"a","timestamp":"2026-12-26T8:00:00Z",` + data + `}`,
		"timestamp, comma":        `{"type":"a","timestamp":"2026-12-26T08:00:00,5Z",` + data + `}`,
		"timestamp, offset 24:00": `{"type":"a","timestamp":"2026-12-26T08:00:00+24:00",` + data + `}`,
		"timestamp, February 30":  `{"type":"a","timestamp":"2026-02-30T08:00:00Z",` + data + `}`,
		"no data":                 `{"type":"a",` + ts + `}`,
		"null data":               `{"type":"a",` + ts + `,"data":null}`,
		"list as data":            `{"type":"a",` + ts + `,"data":[]}`,
		"not UTF-8":               `{"type":"a",` + ts + `,"data":{"x":"` + "\xff" + `"}}`,
	} {
		t.Run(name, func(t *testing.T) {
			if ev, err := (generic.V1{}).Parse(nil, []byte(body)); err == nil || ev != nil {
				t.Errorf("events = %v, error = %v; want only an error", ev, err)
			}
		})
	}
}

// Errors end up in logs, so they never repeat what the sender wrote.
func TestParseErrorHidesBody(t *testing.T) {
	for _, body := range []string{
		`{"type":"a","timestamp":"s3cret","data":{}}`,
		`{"type":"a","timestamp":"2026-12-26T08:00:00Z","data":"s3cret"}`,
		`s3cret`,
	} {
		_, err := generic.V1{}.Parse(nil, []byte(body))
		if err == nil || strings.Contains(err.Error(), "s3cret") || strings.Contains(err.Error(), "'s'") {
			t.Errorf("error for %s = %v", body, err)
		}
	}
}

// The caller may reuse its buffer.
func TestParseCopiesBody(t *testing.T) {
	body := []byte(`{"type":"a","timestamp":"2026-12-26T08:00:00Z","data":{}}`)
	want := string(body)
	ev, err := generic.V1{}.Parse(nil, body)
	if err != nil || len(ev) != 1 {
		t.Fatalf("events = %v, error = %v", ev, err)
	}
	clear(body)
	if string(ev[0].Payload) != want {
		t.Error("the payload shares the caller's buffer")
	}
}
