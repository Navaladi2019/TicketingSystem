//go:build identitystack

package identitystack

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
)

// TICK-1858: an option realm-upgrade doesn't know stops it before any request. Otherwise a mistyped read-only check runs the upgrade,
// which writes to the realm.
func TestRealmUpgradeRefusesUnknownOptionsBeforeAnyRequest(t *testing.T) {
	var requests atomic.Int32
	keycloak := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusTeapot)
	}))
	defer keycloak.Close()
	run := func(t *testing.T, args ...string) string {
		t.Helper()
		requests.Store(0)
		out, err := runUpgradeWith(t, "nava", args, "KEYCLOAK_URL="+keycloak.URL)
		if err == nil {
			t.Fatalf("%q passed:\n%s", args, out)
		}
		return out
	}

	// Control: a run without options, or with a known one, reaches the server.
	for _, args := range [][]string{nil, {"--remove-operators"}, {"--add-operator-web"}, {lockOperatorProfile}, {checkTokenLifetimes}, {checkIntegrationClients}, {showStaffSignIn, uuid.NewString()}} {
		if out := run(t, args...); requests.Load() == 0 {
			t.Fatalf("control: %q sent no request:\n%s", args, out)
		}
	}
	for name, args := range map[string][]string{
		"mistyped":             {"--check-token-lifetime"},
		"other case":           {"--Check-Token-Lifetimes"},
		"with a value":         {"--check-token-lifetimes=true"},
		"one dash":             {"-check-token-lifetimes"},
		"no dash":              {"check-token-lifetimes"},
		"empty":                {""},
		"after a known option": {"--remove-operators", "--check-token-lifetime"},
	} {
		t.Run(name, func(t *testing.T) {
			out := run(t, args...)
			if n := requests.Load(); n != 0 {
				t.Errorf("%q sent %d request(s), want none:\n%s", args, n, out)
			}
			if want := "unknown option " + strconv.Quote(args[len(args)-1]); !strings.Contains(out, want) || !strings.Contains(out, "nothing was changed") {
				t.Errorf("%q: the output does not say %s:\n%s", args, want, out)
			}
		})
	}
}
