package cascade_test

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/outbox"
)

// The package can't import the two that own these names, so it repeats them.
func TestRetryStartNames(t *testing.T) {
	src, err := os.ReadFile("retrystart.go")
	if err != nil {
		t.Fatal(err)
	}
	table, err := os.ReadFile("../../workerguard/runclose.go")
	if err != nil {
		t.Fatal(err)
	}
	code := regexp.MustCompile(`newCloseCode\("(\w+)", RejectLoopLimit\)`).FindSubmatch(table)
	if code == nil {
		t.Fatal("workerguard has no code for RejectLoopLimit")
	}
	for _, want := range []string{
		`interpreterKind = "` + outbox.InterpreterKind + `"`,
		`loopLimitCode   = "` + string(code[1]) + `"`,
	} {
		if !strings.Contains(string(src), want) {
			t.Errorf("retrystart.go has no %s", want)
		}
	}
}
