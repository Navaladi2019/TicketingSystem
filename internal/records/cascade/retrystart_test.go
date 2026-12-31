package cascade_test

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/outbox"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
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
	ids, err := os.ReadFile("retryai.go")
	if err != nil {
		t.Fatal(err)
	}
	tenant, run := uuid.New(), uuid.New()
	id := strings.NewReplacer(tenant.String(), `" + tenant.String() + "`, outbox.InterpreterKind, `" + interpreterKind + "`, run.String(), `" + run.String() + "`).
		Replace(workerguard.WorkflowID(tenant, outbox.InterpreterKind, run))
	if !strings.Contains(string(ids), `"wf:`+id+`:" + step.String()`) {
		t.Errorf("retryai.go doesn't build the key of the workflow id %s", id)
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
