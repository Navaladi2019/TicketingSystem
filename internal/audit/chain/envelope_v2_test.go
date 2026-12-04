package chain

import (
	"bytes"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
)

// v2Envelope is baseEnvelope as envelope v2 (ADR-007 D5, PLAN-008 C5).
func v2Envelope(via *string) Envelope {
	e := baseEnvelope()
	e.EnvelopeVersion = EnvelopeV2
	e.ViaClientID = via
	return e
}

// TestEnvelopeV1CarryingAV2MemberIsRejected is the no-downgrade rule of
// PLAN-008 C5: a v1 envelope (no envelope_version member) that carries
// via_client_id, or that carries envelope_version with any value but 2, is
// invalid. Otherwise an attacker could relabel a v2 entry as v1, or write a
// v1 entry that claims a host app the hash never covered.
func TestEnvelopeV1CarryingAV2MemberIsRejected(t *testing.T) {
	b, err := CanonicalEnvelope(baseEnvelope())
	if err != nil {
		t.Fatal(err)
	}
	v1 := string(b)
	add := func(member string) []byte { return []byte(strings.Replace(v1, `{`, `{`+member+`,`, 1)) }
	cases := []struct {
		name string
		in   []byte
		want string
	}{
		{"v1-with-via-client-id", add(`"via_client_id":"host-app"`),
			"chain: invalid envelope: via_client_id: present only in envelope v2"},
		{"v1-with-via-client-id-null", add(`"via_client_id":null`),
			"chain: invalid envelope: via_client_id: present only in envelope v2"},
		{"v1-with-envelope-version-1", add(`"envelope_version":1`),
			"chain: invalid envelope: envelope_version: want 2 (a v1 envelope has no envelope_version member)"},
		{"v2-without-via-client-id", add(`"envelope_version":2`),
			`chain: invalid envelope: missing member "via_client_id" (envelope v2 always emits it)`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var e Envelope
			err := e.UnmarshalJSON(c.in)
			if !errors.Is(err, ErrInvalidEnvelope) || err.Error() != c.want {
				t.Fatalf("err = %v, want %s", err, c.want)
			}
			if !reflect.DeepEqual(e, Envelope{}) {
				t.Fatal("a rejected envelope was partly written")
			}
		})
	}

	// The encoder refuses the same downgrade: a v1 envelope with a client id
	// has no canonical form, so it can never be hashed or sealed.
	e := baseEnvelope()
	e.ViaClientID = new("host-app")
	if _, err := CanonicalEnvelope(e); !errors.Is(err, ErrInvalidEnvelope) {
		t.Fatalf("v1 with via_client_id encoded: err = %v", err)
	}
	e = baseEnvelope()
	e.EnvelopeVersion = 3
	if _, err := CanonicalEnvelope(e); !errors.Is(err, ErrInvalidEnvelope) {
		t.Fatalf("envelope_version 3 encoded: err = %v", err)
	}
}

// TestEnvelopeV1BytesFrozen: v1 (version 0 or 1, no client id) is today's
// bytes, the literal pinned by TestCanonicalEnvelopeLiteral.
func TestEnvelopeV1BytesFrozen(t *testing.T) {
	b0, err := CanonicalEnvelope(baseEnvelope())
	if err != nil {
		t.Fatal(err)
	}
	e := baseEnvelope()
	e.EnvelopeVersion = EnvelopeV1
	b1, err := CanonicalEnvelope(e)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(b0, b1) {
		t.Fatalf("explicit v1 %s differs from the zero value %s", b1, b0)
	}
	if bytes.Contains(b0, []byte("envelope_version")) || bytes.Contains(b0, []byte("via_client_id")) {
		t.Fatalf("v1 bytes carry a v2 member: %s", b0)
	}
}

// TestEnvelopeV2CanonicalLiteral pins v2 by hand: the v1 members plus
// "envelope_version":2 and via_client_id, both in JCS key order, the client
// id emitted as null when there is none.
func TestEnvelopeV2CanonicalLiteral(t *testing.T) {
	const prefix = `{"action":"update","actor_principal_id":null,"actor_system":"workflow","backfilled":false,` +
		`"causation_depth":0,"causation_id":null,"change_set_id":null,"content_sha256":null,"diff_sha256":null,` +
		`"diff_truncated":false,"domain":"record","entity_definition_id":null,"envelope_version":2,` +
		`"id":"0190f3a0-0000-7000-8000-000000000101","occurred_at":"2026-11-02T10:00:00.000000Z",` +
		`"request_id":null,"source":"workflow","source_ref":null,"subject_id":"0190f3a0-0000-7000-8000-0000000000e1",` +
		`"subject_type":"record","tenant_id":"0190f3a0-0000-7000-8000-000000000001","version_after":null,"version_before":null,`
	for _, c := range []struct {
		via  *string
		want string
	}{
		{nil, prefix + `"via_client_id":null}`},
		{new("host-app"), prefix + `"via_client_id":"host-app"}`},
	} {
		got, err := CanonicalEnvelope(v2Envelope(c.via))
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != c.want {
			t.Fatalf("got  %s\nwant %s", got, c.want)
		}
		var back Envelope
		if err := json.Unmarshal(got, &back); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(back, v2Envelope(c.via)) {
			t.Fatalf("round trip: got %+v", back)
		}
	}
}

// TestEnvelopeV2MembersAreHashed: flipping via_client_id, setting it, or
// relabelling a v2 envelope as v1 each changes envelope_sha256; removing
// envelope_version alone leaves an envelope that does not parse.
func TestEnvelopeV2MembersAreHashed(t *testing.T) {
	hash := func(e Envelope) [32]byte {
		t.Helper()
		h, err := EnvelopeSHA256(e)
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	withX := hash(v2Envelope(new("host-app-x")))
	if withX == hash(v2Envelope(new("host-app-y"))) {
		t.Error("changing via_client_id did not change envelope_sha256")
	}
	if withX == hash(v2Envelope(nil)) {
		t.Error("clearing via_client_id did not change envelope_sha256")
	}
	if hash(v2Envelope(nil)) == hash(baseEnvelope()) {
		t.Error("v2 with a null client id hashes like v1")
	}

	b, err := CanonicalEnvelope(v2Envelope(new("host-app-x")))
	if err != nil {
		t.Fatal(err)
	}
	stripped := bytes.Replace(b, []byte(`"envelope_version":2,`), nil, 1)
	var e Envelope
	if err := json.Unmarshal(stripped, &e); !errors.Is(err, ErrInvalidEnvelope) {
		t.Fatalf("v2 without envelope_version parsed: err = %v", err)
	}
}

// TestEnvelopeV2MemberValues: one encoding per value.
func TestEnvelopeV2MemberValues(t *testing.T) {
	b, err := CanonicalEnvelope(v2Envelope(nil))
	if err != nil {
		t.Fatal(err)
	}
	canon := string(b)
	for _, c := range []struct{ old, repl string }{
		{`"envelope_version":2`, `"envelope_version":"2"`},
		{`"envelope_version":2`, `"envelope_version":2.0`},
		{`"envelope_version":2`, `"envelope_version":3`},
		{`"envelope_version":2`, `"envelope_version":null`},
		{`"via_client_id":null`, `"via_client_id":""`},
		{`"via_client_id":null`, `"via_client_id":1`},
		{`"via_client_id":null`, `"via_client_id":"a\u0000b"`},
	} {
		var e Envelope
		in := strings.Replace(canon, c.old, c.repl, 1)
		if err := json.Unmarshal([]byte(in), &e); !errors.Is(err, ErrInvalidEnvelope) {
			t.Errorf("%s: err = %v, want ErrInvalidEnvelope", c.repl, err)
		}
	}
}
