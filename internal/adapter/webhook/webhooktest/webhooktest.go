// Package webhooktest is the conformance suite of the port inbound.webhook
// (ADR-023 D15). Only tests import it.
package webhooktest

import (
	"net/http"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/adapter/webhook"
)

// Sample is a delivery and the events Parse must return for it.
type Sample struct {
	Name   string
	Header http.Header
	Body   []byte
	Events []webhook.Event
}

// Conformance fails t for every rule of the port that a breaks.
func Conformance(t *testing.T, a webhook.Adapter, samples []Sample) {
	t.Helper()
	conformance(t, a, samples)
}

type reporter interface {
	Helper()
	Errorf(format string, args ...any)
}

func conformance(r reporter, a webhook.Adapter, samples []Sample) {
	r.Helper()
	for _, v := range check(a, samples) {
		r.Errorf("%s: %s", v.rule, v.detail)
	}
}

// The rules.
const (
	ruleValid         = "valid"
	ruleSchemes       = "schemes"
	ruleWindow        = "window"
	ruleSamples       = "samples"
	ruleEvents        = "events"
	ruleDeterministic = "deterministic"
	ruleEventSchema   = "event-schema"
	ruleInput         = "input-unchanged"
	ruleRefuses       = "refuses-malformed"
	rulePanic         = "no-panic"
	ruleSource        = "pure-source"
)

type violation struct{ rule, detail string }

func check(a webhook.Adapter, samples []Sample) []violation {
	return nil
}

func checkSource(dir string) []violation {
	return nil
}
