package identity_test

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/identity"
)

// ADR-029 D3a: the operator's name and email are in no log, however an
// Operator reaches one.
func TestOperatorLogsTheSubjectOnly(t *testing.T) {
	t.Parallel()
	op := identity.Operator{PrincipalID: "op-1", Issuer: "https://id.test/realms/ops", Name: "Pat Nine", Email: "pat@nava.test"}
	for name, handler := range map[string]func(*bytes.Buffer) slog.Handler{
		"json": func(b *bytes.Buffer) slog.Handler { return slog.NewJSONHandler(b, nil) },
		"text": func(b *bytes.Buffer) slog.Handler { return slog.NewTextHandler(b, nil) },
	} {
		var buf bytes.Buffer
		slog.New(handler(&buf)).InfoContext(t.Context(), "x", slog.Any("operator", op), slog.Any("pointer", &op))
		line := buf.String()
		if strings.Count(line, "op-1") != 2 {
			t.Errorf("%s: the subject is not logged: %s", name, line)
		}
		for _, private := range []string{"Pat", "pat@nava.test", "id.test"} {
			if strings.Contains(line, private) {
				t.Errorf("%s: the log line holds %q: %s", name, private, line)
			}
		}
	}
}
