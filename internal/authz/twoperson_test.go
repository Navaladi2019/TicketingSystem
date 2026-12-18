package authz

import (
	"errors"
	"testing"

	"github.com/google/uuid"
)

// Until S56 nothing can check an AI run, so each writer refuses one before it
// reads or writes anything: the nil transaction would panic (TICK-1420).
func TestAIRunIsRefusedBeforeAnyStatement(t *testing.T) {
	run := uuid.New()
	by := Publisher{Principal: &run, AIRunID: &run}
	if _, err := CreateChangeRequest(t.Context(), nil, ChangeRequestInput{Kind: ChangeRequestACL, By: by}); !errors.Is(err, ErrAIRunNotAccepted) {
		t.Errorf("CreateChangeRequest = %v, want ErrAIRunNotAccepted", err)
	}
	if _, err := publishRaw(t.Context(), nil, publication{by: by}); !errors.Is(err, ErrAIRunNotAccepted) {
		t.Errorf("publishRaw = %v, want ErrAIRunNotAccepted", err)
	}
}

func TestSharedEmail(t *testing.T) {
	s := func(v string) *string { return &v }
	for _, c := range []struct {
		a, b *string
		want bool
	}{
		{s("a@x.test"), s("a@x.test"), true},
		{s(" A@X.test"), s("a@x.TEST "), true},
		{s("a@x.test"), s("b@x.test"), false},
		// An address that is not known cannot show two people (ADR-012-E1).
		{s(""), s(" "), true},
		{s(" "), s("a@x.test"), true},
		{nil, nil, true},
		{nil, s("a@x.test"), true},
	} {
		if got := sharedEmail(c.a, c.b); got != c.want {
			t.Errorf("sharedEmail(%v, %v) = %v, want %v", c.a, c.b, got, c.want)
		}
	}
}

func TestSharedLink(t *testing.T) {
	const okta1, okta2, google1 = `[{"identityProvider": "okta", "userId": "1"}]`, `[{"identityProvider": "okta", "userId": "2"}]`, `[{"identityProvider": "google", "userId": "1"}]`
	const marker = `[{"identityProvider": "okta"}]`
	for _, c := range []struct {
		name string
		a, b []byte
		want bool
	}{
		{"none", []byte(`[]`), []byte(`[]`), false},
		{"same", []byte(okta1), []byte(okta1), true},
		{"another user of the provider", []byte(okta1), []byte(okta2), false},
		{"the same id at another provider", []byte(okta1), []byte(google1), false},
		{"a marker hides the id", []byte(okta1), []byte(marker), true},
		{"a marker of another provider", []byte(google1), []byte(marker), false},
		{"never synced", nil, []byte(`[]`), true},
	} {
		for _, pair := range [][2][]byte{{c.a, c.b}, {c.b, c.a}} {
			if got, err := sharedLink(pair[0], pair[1]); err != nil || got != c.want {
				t.Errorf("%s: sharedLink(%s, %s) = %v, %v, want %v", c.name, pair[0], pair[1], got, err, c.want)
			}
		}
	}
	if _, err := sharedLink([]byte(`{`), []byte(`[]`)); err == nil {
		t.Error("broken links: no error")
	}
}
