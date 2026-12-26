package catalog

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/adapter/webhook"
	"github.com/Navaladi2019/TicketingSystem/internal/adapter/webhook/webhooktest"
	"github.com/Navaladi2019/TicketingSystem/internal/adapter/webhook/webhooktest/testdata/fixture"
)

// samples holds the conformance samples of every catalogue entry, by
// "key version".
func samples() map[string][]webhooktest.Sample {
	const (
		plain = `{"type":"ticket.created","timestamp":"2026-12-26T08:00:00Z","data":{"id":"42"}}`
		extra = ` {"data": {}, "timestamp": "2026-12-26T13:30:00.125+05:30", "type": "ü", "id": "evt_1"}` + "\n"
	)
	return map[string][]webhooktest.Sample{
		"webhook.generic 1": {
			{Name: "plain", Body: []byte(plain), Events: []webhook.Event{{Type: "ticket.created", Payload: json.RawMessage(plain)}}},
			{Name: "extra property", Body: []byte(extra), Events: []webhook.Event{{Type: "ü", Payload: json.RawMessage(extra)}}},
		},
	}
}

// An entry without samples fails the suite.
func TestWebhooksConform(t *testing.T) {
	all := samples()
	for _, a := range Webhooks() {
		d := a.Descriptor()
		id := fmt.Sprintf("%s %d", d.Key, d.Version)
		t.Run(id, func(t *testing.T) { webhooktest.Conformance(t, a, all[id]) })
	}
}

func TestValidate(t *testing.T) {
	if err := Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestValidateRules(t *testing.T) {
	v1, v2, invalid, bearer := fixture.New(), fixture.New(), fixture.New(), fixture.New()
	v2.Desc.Version = 2
	invalid.Desc.Port = "outbound.fax"
	bearer.SchemeList = []webhook.Scheme{webhook.SchemeA2ABearer}
	doorbell := bearer
	doorbell.Doorbell = true
	for _, tc := range []struct {
		name string
		list []webhook.Adapter
		want string // "" = accepted
	}{
		{"two versions", []webhook.Adapter{v1, v2}, ""},
		{"same key and version", []webhook.Adapter{v1, v2, v1}, "webhook.fixture version 1 is listed twice"},
		{"invalid descriptor", []webhook.Adapter{v2, invalid}, "outbound.fax"},
		{"a2a-bearer, not doorbell-only", []webhook.Adapter{v2, bearer}, "a2a-bearer"},
		{"a2a-bearer, doorbell-only", []webhook.Adapter{v2, doorbell}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := validate(tc.list)
			if tc.want == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want one about %q", err, tc.want)
			}
		})
	}
}
