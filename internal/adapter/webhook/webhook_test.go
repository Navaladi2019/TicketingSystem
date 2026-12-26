package webhook_test

import (
	"strings"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/adapter/webhook"
	"github.com/Navaladi2019/TicketingSystem/internal/adapter/webhook/webhooktest/testdata/fixture"
)

// ADR-023 D15a, ADR-011-A2 A2-3.
func TestValidateA2ABearerNeedsDoorbellOnly(t *testing.T) {
	a := fixture.New()
	a.SchemeList = []webhook.Scheme{webhook.SchemeHMACSHA256, webhook.SchemeA2ABearer}
	if err := webhook.Validate(a); err == nil || !strings.Contains(err.Error(), "a2a-bearer") {
		t.Errorf("DoorbellOnly false: error = %v, want a refusal of a2a-bearer", err)
	}
	a.Doorbell = true
	if err := webhook.Validate(a); err != nil {
		t.Errorf("DoorbellOnly true: %v", err)
	}
}

func TestValidateRefusesInvalidDescriptor(t *testing.T) {
	a := fixture.New()
	a.Desc.Version = 0
	if err := webhook.Validate(a); err == nil || !strings.Contains(err.Error(), "version") {
		t.Errorf("error = %v, want a refusal of the version", err)
	}
}

func TestSchemeKnown(t *testing.T) {
	for s, want := range map[webhook.Scheme]bool{
		"hmac-sha256": true, "mtls-pinned": true, "provider-jwt": true, "a2a-bearer": true, "": false, "basic": false,
	} {
		if s.Known() != want {
			t.Errorf("Known(%q) = %v", s, !want)
		}
	}
}
