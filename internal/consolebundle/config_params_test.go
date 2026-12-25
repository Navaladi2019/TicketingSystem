package consolebundle_test

import (
	"net/http"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/consolebundle"
)

// ADR-016 D11: another app passes its own config path and client id.
func TestConfigPathAndClientIDAreParameters(t *testing.T) {
	t.Parallel()
	h, err := consolebundle.Handler(bundle(), consolebundle.Config{
		Issuer: issuer, BuildID: "b1", ConfigPath: "/other/config.json", ClientID: "other-web",
	})
	if err != nil {
		t.Fatal(err)
	}
	rec := do(h, http.MethodGet, "/other/config.json")
	want := `{"issuer":"` + issuer + `","client_id":"other-web","build_id":"b1"}`
	if rec.Code != 200 || rec.Body.String() != want || rec.Header().Get("Content-Type") != "application/json" {
		t.Errorf("config: %d %q, want %q", rec.Code, rec.Body.String(), want)
	}
	// The default path is not a second copy: it is a missing file.
	if rec := do(h, http.MethodGet, consolebundle.ConfigPath); rec.Code != http.StatusNotFound {
		t.Errorf("default config path: %d, want 404", rec.Code)
	}
}
