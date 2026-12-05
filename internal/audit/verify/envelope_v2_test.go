package verify_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/audit/verify"
	vt "github.com/Navaladi2019/TicketingSystem/internal/audit/verify/verifytest"
)

// ADR-007 D5, PLAN-008 C5, CI-E12: an export whose chain mixes v1 and v2
// entries verifies in both encodings; a v1 entry that carries either v2
// member is malformed_line (no downgrade forgery); a v2 entry with
// envelope_version removed is malformed_line too, and one with
// via_client_id flipped is envelope_sha256_mismatch.
func TestEnvelopeV2MixedChain(t *testing.T) {
	honest := vt.Build(vt.Options{}).Bytes()
	const version = `"envelope_version":2,`
	if n := bytes.Count(honest, []byte(version)); n != 2 {
		t.Fatalf("the built file has %d v2 lines, want 2 (the v2 vectors)", n)
	}
	split := func(b []byte) []string { return strings.Split(strings.TrimSuffix(string(b), "\n"), "\n") }
	for name, b := range map[string][]byte{"jsonl": honest, "csv": vt.CSV(split(honest))} {
		if r := run(t, b); r.Outcome != verify.OutcomePass {
			t.Errorf("%s honest: %s (%s), want pass", name, r.Outcome, describe(r))
		}
	}

	wantReason := func(name string, b []byte, reason string) {
		t.Helper()
		for enc, f := range map[string][]byte{"jsonl": b, "csv": vt.CSV(split(b))} {
			r := run(t, f)
			if r.Outcome != verify.OutcomeTampered || r.Failure == nil || r.Failure.Reason != reason {
				t.Errorf("%s %s: %s (%s), want tampered with %s", enc, name, r.Outcome, describe(r), reason)
			}
		}
	}
	// The first v1 entry line: its envelope opens with "action".
	const v1Env = `"envelope":{"action":"create"`
	if !bytes.Contains(honest, []byte(v1Env)) {
		t.Fatal("no v1 entry line to forge")
	}
	forge := func(member string) []byte {
		return bytes.Replace(honest, []byte(v1Env), []byte(`"envelope":{`+member+`"action":"create"`), 1)
	}
	for _, member := range []string{`"via_client_id":"host-app-x",`, `"envelope_version":1,`} {
		wantReason("v1 carrying "+member, forge(member), verify.ReasonMalformedLine)
	}
	// JSONL only: in CSV an empty via_client_id cell under an empty
	// envelope_version cell is the v1 row itself, so a null member has no
	// CSV spelling to forge.
	if r := run(t, forge(`"via_client_id":null,`)); r.Failure == nil || r.Failure.Reason != verify.ReasonMalformedLine {
		t.Errorf("jsonl v1 carrying via_client_id null: %s (%s), want malformed_line", r.Outcome, describe(r))
	}
	wantReason("v2 without envelope_version", bytes.Replace(honest, []byte(version), nil, 1), verify.ReasonMalformedLine)
	wantReason("v2 via_client_id flipped",
		bytes.Replace(honest, []byte(`"via_client_id":"host-app-x"`), []byte(`"via_client_id":"host-app-z"`), 1),
		verify.ReasonEnvelopeMismatch)
}
