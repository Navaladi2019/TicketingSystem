package server_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/config"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/telemetry"
	"github.com/Navaladi2019/TicketingSystem/internal/server"
)

type namedOperator struct{}

func (namedOperator) ResolveOperator(context.Context, string) (identity.Operator, error) {
	return identity.Operator{PrincipalID: "op-1", Issuer: "https://id.test/realms/ops", Name: "Pat Nine", Email: "pat@nava.test"}, nil
}

// ADR-029 D3a: no log line of an operator request holds the operator's name or
// email, whether the request succeeds or fails.
func TestOperatorRequestLogsNoNameOrEmail(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		err  error
		want int
	}{
		"created": {nil, http.StatusCreated},
		"failed":  {errors.New("database down"), http.StatusInternalServerError},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			tel, err := telemetry.New(t.Context(), config.Telemetry{})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = tel.Shutdown(context.Background()) })
			var buf bytes.Buffer
			log := slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
			h, err := newTestHandler(log, tel, stubResolver{}, stubPaths{}, server.WithOperator(namedOperator{}, &stubOnboarder{err: tc.err}))
			if err != nil {
				t.Fatal(err)
			}
			if rec := postOnboard(t, h, "op-token", "k1", onboardBody, "", nil); rec.Code != tc.want {
				t.Fatalf("status %d: %s", rec.Code, rec.Body)
			}
			if buf.Len() == 0 {
				t.Fatal("control: nothing was logged")
			}
			for _, private := range []string{"Pat Nine", "pat@nava.test"} {
				if strings.Contains(buf.String(), private) {
					t.Errorf("a log line holds %q:\n%s", private, buf.String())
				}
			}
		})
	}
}
