package server

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"

	"github.com/Navaladi2019/TicketingSystem/api"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
)

func TestParseStateChangeAccepts(t *testing.T) {
	for _, c := range []struct {
		name, body string
		want       stateChange
	}{
		{"suspend", `{"state":"suspended","confirm_domain":"Acme.TEST","reason_code":"nonpayment","reference":"TICK-1/a_b.c"}`,
			stateChange{state: "suspended", reason: "nonpayment", reference: "TICK-1/a_b.c"}},
		{"suspend without a domain is for the later check", `{"state":"suspended","reason_code":"security"}`,
			stateChange{state: "suspended", reason: "security"}},
		{"reactivate", `{"state":"active","reason_code":"payment_received"}`, stateChange{state: "active", reason: "payment_received"}},
		{"reference of 64", `{"state":"active","reason_code":"other","reference":"` + strings.Repeat("a", 64) + `"}`,
			stateChange{state: "active", reason: "other", reference: strings.Repeat("a", 64)}},
	} {
		got, perr := parseStateChange(json.RawMessage(c.body))
		if perr != nil {
			t.Errorf("%s: %v", c.name, perr.fields)
			continue
		}
		if got.state != c.want.state || got.reason != c.want.reason || got.reference != c.want.reference {
			t.Errorf("%s: got %+v, want %+v", c.name, got, c.want)
		}
	}
}

func TestParseStateChangeRefuses(t *testing.T) {
	for _, c := range []struct{ name, body, pointer, rule string }{
		{"empty", ``, "", "required"},
		{"not an object", `[]`, "", "type"},
		{"unknown member", `{"state":"active","reason_code":"other","access_two_person":false}`, "", "unknown_member"},
		{"no state", `{"reason_code":"other"}`, "/state", "required"},
		{"state type", `{"state":1,"reason_code":"other"}`, "/state", "type"},
		{"state null", `{"state":null,"reason_code":"other"}`, "/state", "type"},
		{"unknown state", `{"state":"provisioning","reason_code":"other"}`, "/state", "enum"},
		{"no reason", `{"state":"active"}`, "/reason_code", "required"},
		{"reason type", `{"state":"active","reason_code":true}`, "/reason_code", "type"},
		{"suspend reason on reactivate", `{"state":"active","reason_code":"nonpayment"}`, "/reason_code", "enum"},
		{"reactivate reason on suspend", `{"state":"suspended","reason_code":"payment_received","confirm_domain":"a.test"}`, "/reason_code", "enum"},
		{"reference empty", `{"state":"active","reason_code":"other","reference":""}`, "/reference", "pattern"},
		{"reference too long", `{"state":"active","reason_code":"other","reference":"` + strings.Repeat("a", 65) + `"}`, "/reference", "pattern"},
		{"reference space", `{"state":"active","reason_code":"other","reference":"a b"}`, "/reference", "pattern"},
		{"reference type", `{"state":"active","reason_code":"other","reference":5}`, "/reference", "type"},
		{"domain on reactivate", `{"state":"active","reason_code":"other","confirm_domain":"a.test"}`, "/confirm_domain", "not_allowed"},
		{"domain type", `{"state":"suspended","reason_code":"other","confirm_domain":3}`, "/confirm_domain", "type"},
	} {
		_, perr := parseStateChange(json.RawMessage(c.body))
		if perr == nil || perr.code != problem.InvalidTenantStateChange || len(perr.fields) != 1 || perr.fields[0].Pointer != c.pointer || perr.fields[0].Rule != c.rule {
			t.Errorf("%s: got %+v, want 422 %s %s", c.name, perr, c.pointer, c.rule)
		}
	}
}

// A refusal never echoes the request: the unknown member's name is not in it.
func TestParseStateChangeDoesNotEchoInput(t *testing.T) {
	_, perr := parseStateChange(json.RawMessage(`{"state":"active","reason_code":"other","secret-name":1}`))
	if perr == nil || strings.Contains(perr.fields[0].Pointer+perr.fields[0].Rule+perr.fields[0].Detail+perr.Error(), "secret-name") {
		t.Fatalf("echoed: %+v", perr)
	}
}

func TestLowerASCII(t *testing.T) {
	if got := lowerASCII("ACME.Test-1"); got != "acme.test-1" {
		t.Errorf("got %q", got)
	}
	if got := lowerASCII("É.test"); got != "É.test" {
		t.Errorf("non-ASCII changed: %q", got)
	}
}

// Both series start at 0, so the first suspension is a rise from 0.
func TestStateChangeCounterStartsBothSeriesAtZero(t *testing.T) {
	reader := metric.NewManualReader()
	c, err := newStateChangeCounter(context.Background(), metric.NewMeterProvider(metric.WithReader(reader)))
	if err != nil {
		t.Fatal(err)
	}
	read := func() map[string]int64 {
		var rm metricdata.ResourceMetrics
		if err := reader.Collect(context.Background(), &rm); err != nil {
			t.Fatal(err)
		}
		out := map[string]int64{}
		for _, sm := range rm.ScopeMetrics {
			for _, m := range sm.Metrics {
				if m.Name != StateChangesMetric {
					continue
				}
				sum, ok := m.Data.(metricdata.Sum[int64])
				if !ok {
					t.Fatalf("data is %T", m.Data)
				}
				for _, dp := range sum.DataPoints {
					v, _ := dp.Attributes.Value("to")
					if dp.Attributes.Len() != 1 {
						t.Errorf("attributes = %v, want only `to`", dp.Attributes)
					}
					out[v.AsString()] = dp.Value
				}
			}
		}
		return out
	}
	if got := read(); len(got) != 2 || got["suspended"] != 0 || got["active"] != 0 {
		t.Fatalf("at start = %v, want suspended=0 active=0", got)
	}
	_ = c
}

func TestStateConflictErrorIsNotAProblem(t *testing.T) {
	var pe *problemError
	if errors.As(error(&stateConflict{current: 3}), &pe) {
		t.Fatal("a conflict is its own 412, not a problemError")
	}
}

// Without an operator in the context, or with one that has no id, both routes
// refuse before they look at the database: an audit entry needs its actor.
func TestTenantStateRoutesNeedAnOperator(t *testing.T) {
	h := &handlers{}
	for name, ctx := range map[string]context.Context{
		"no operator":     t.Context(),
		"operator, no id": context.WithValue(t.Context(), operatorCtxKey{}, operatorCall{}),
	} {
		if _, err := h.SetTenantState(ctx, api.SetTenantStateRequestObject{}); !errors.Is(err, errNoPrincipal) {
			t.Errorf("%s: set state: %v", name, err)
		}
		if _, err := h.ListTenantAudit(ctx, api.ListTenantAuditRequestObject{}); !errors.Is(err, errNoPrincipal) {
			t.Errorf("%s: list audit: %v", name, err)
		}
	}
}
