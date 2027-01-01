package modelcall_test

import (
	"testing"

	"golang.org/x/tools/go/analysis/analysistest"

	"github.com/Navaladi2019/TicketingSystem/tools/navalint/modelcall"
)

const mod = "github.com/Navaladi2019/TicketingSystem/"

func run(t *testing.T, pkgs ...string) {
	t.Helper()
	for _, p := range pkgs {
		analysistest.Run(t, analysistest.TestData(), modelcall.Analyzer, mod+p)
	}
}

// TestReported: a wrong call and a wrong import are reported, also next to the
// allowed package; a _test.go file and another type's Chat are not.
func TestReported(t *testing.T) { run(t, "internal/assist", "internal/ai/agent/sub") }

// TestCmd may build an adapter but not call it.
func TestCmd(t *testing.T) { run(t, "cmd/worker") }

// TestAllowed: the package that checks the settings, and the adapters' tests.
func TestAllowed(t *testing.T) { run(t, "internal/ai/agent", "internal/ai/model/contracttest") }
