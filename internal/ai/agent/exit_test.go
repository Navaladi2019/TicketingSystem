package agent

import (
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
)

// ADR-012-A3 CI-2, the pure part: every row and column of "Which path". The
// first match wins from right to left, so a failure beats a timeout.
func TestADR012A3CI2WhichPath(t *testing.T) {
	const (
		next     = workerguard.ExitNext
		rejected = workerguard.ExitOnRejected
		timeout  = workerguard.ExitOnTimeout
		failed   = workerguard.ExitOnError
	)
	for _, row := range []struct {
		applied  int
		rejected bool
		finished workerguard.Exit
	}{
		{0, false, next},
		{0, true, rejected},
		{1, false, next},
		{1, true, next},
		{9, true, next},
	} {
		for _, col := range []struct {
			timedOut, failed bool
			want             workerguard.Exit
		}{
			{false, false, row.finished},
			{true, false, timeout},
			{false, true, failed},
			{true, true, failed},
		} {
			o := Outcome{Applied: row.applied, Rejected: row.rejected, TimedOut: col.timedOut, Failed: col.failed}
			if got := o.Exit(); got != col.want {
				t.Errorf("%+v: %s, want %s", o, got, col.want)
			}
		}
	}
}
