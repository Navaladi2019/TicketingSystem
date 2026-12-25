package a2a_test

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/a2a"
	"github.com/Navaladi2019/TicketingSystem/internal/ai/external"
)

// ADR-023 D4: a credential belongs to its destination. The host that serves
// the card, and a host that only the card names, are not that destination.
func TestCredentialStaysAtItsDestination(t *testing.T) {
	t.Parallel()
	named := serve(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("a host that only the card names was called, with credential %q", r.Header.Get("Authorization"))
		_, _ = io.WriteString(w, `{"id":"t-1","contextId":"c","status":{"state":"TASK_STATE_WORKING"}}`)
	})
	var atCardHost string
	cardHost := serve(t, func(w http.ResponseWriter, r *http.Request) {
		atCardHost = r.Header.Get("Authorization")
		_, _ = io.WriteString(w, cardJSON(named, restBound, "1.0"))
	})
	a, _ := local(t, as("OUR-CREDENTIAL", cardHost))
	card, _, err := a.FetchCard(t.Context(), cardHost)
	if err != nil {
		t.Fatal(err)
	}
	if atCardHost != "" {
		t.Errorf("the card fetch sent our credential: %q", atCardHost)
	}
	if card.URL != named {
		t.Errorf("card.URL = %s, want %s", card.URL, named)
	}
	for _, call := range calls(a, card) {
		_, err := call(t.Context())
		wantCode(t, err, external.CodeEndpointRefused)
	}
}

// The destination is scheme, host, port and path; the tenant in a card's
// interface is a part of the path.
func TestCredentialDestination(t *testing.T) {
	t.Parallel()
	const bound = "https://agent.example.com/a2a"
	var sent int
	a, err := a2a.NewForTest(nil, a2a.Config{Credential: &a2a.Credential{BaseURL: bound, Wrap: func(http.RoundTripper) http.RoundTripper {
		return roundTrip(func(*http.Request) (*http.Response, error) { sent++; return nil, errors.New("sent") })
	}}})
	if err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		url, tenant string
		ok          bool
	}{
		"same":             {bound, "", true},
		"same, spelled":    {"HTTPS://Agent.example.com:443/a2a/", "", true},
		"path by tenant":   {"https://agent.example.com", "a2a", true},
		"scheme":           {"http://agent.example.com/a2a", "", false},
		"http on 443":      {"http://agent.example.com:443/a2a", "", false},
		"host":             {"https://agent.example.com.evil.example/a2a", "", false},
		"port":             {"https://agent.example.com:8443/a2a", "", false},
		"other path":       {"https://agent.example.com/a2a-other", "", false},
		"path below":       {bound + "/x", "", false},
		"path above":       {"https://agent.example.com", "", false},
		"dots":             {bound + "/../other", "", false},
		"tenant":           {bound, "other", false},
		"tenant with dots": {bound, "..", false},
	} {
		t.Run(name, func(t *testing.T) {
			sent = 0
			card := &external.Card{Raw: json.RawMessage(strings.Replace(cardJSON(tc.url, restBound, "1.0"), `"url"`, `"tenant":"`+tc.tenant+`","url"`, 1))}
			_, err := a.Get(t.Context(), card, "t-1")
			want := external.CodeEndpointRefused
			if tc.ok {
				want = external.CodeUnavailable
			}
			wantCode(t, err, want)
			if (sent == 1) != tc.ok {
				t.Errorf("%d requests with the credential, want sent = %v", sent, tc.ok)
			}
		})
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
