package server

import (
	"strconv"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/api"
)

func uris(n int) []string {
	us := make([]string, n)
	for i := range us {
		us[i] = "https://host.example/" + strconv.Itoa(i)
	}
	return us
}

// The OpenAPI schema caps both lists at 20 before the handler runs; the
// handler repeats the rule, so a body that reaches it another way (a schema
// change, a direct call) is still refused. Reached directly, because the
// request path never gets here.
func TestValidateRegistrationCountRules(t *testing.T) {
	ok := api.RegisterEmbeddingClientRequest{
		ClientId: "host-1", DisplayName: "Sample host app", Kind: "browser",
		RedirectUris: uris(1), WebOrigins: []string{"https://host.example"},
	}
	if bad, refused := validateRegistration(ok); len(bad)+len(refused) != 0 {
		t.Fatalf("valid body refused: %v %v", bad, refused)
	}
	for name, mod := range map[string]func(*api.RegisterEmbeddingClientRequest){
		"no redirect uris": func(b *api.RegisterEmbeddingClientRequest) { b.RedirectUris = nil },
		"21 redirect uris": func(b *api.RegisterEmbeddingClientRequest) { b.RedirectUris = uris(maxHostURIs + 1) },
		"21 web origins":   func(b *api.RegisterEmbeddingClientRequest) { b.WebOrigins = uris(maxHostURIs + 1) },
	} {
		b := ok
		mod(&b)
		bad, _ := validateRegistration(b)
		found := false
		for _, f := range bad {
			found = found || f.Rule == "count"
		}
		if !found {
			t.Errorf("%s: %v, want a count refusal", name, bad)
		}
	}
}
