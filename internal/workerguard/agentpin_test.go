package workerguard

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// ADR-012 R7: a run finishes on the versions it started on, and their names are
// in its queue's. An upgrade in go.mod alone would put the new version on the
// old queue, where it must continue runs that it may not be able to replay. See
// docs/operator/agent-versions.md.
func TestAgentPinIsWhatWeBuild(t *testing.T) {
	b, err := os.ReadFile("../../go.mod")
	if err != nil {
		t.Fatal(err)
	}
	version := func(module string) string {
		m := regexp.MustCompile(`(?m)^\s*(?:require )?` + regexp.QuoteMeta(module) + ` v(\S+)`).FindSubmatch(b)
		if m == nil {
			t.Fatalf("go.mod has no %s", module)
		}
		return string(m[1])
	}
	want := "gadk" + version("go.temporal.io/googleadk") + "-adk" + version("google.golang.org/adk/v2")
	// Behind it a suffix may follow, for a change of our own workflow.
	if AgentPin != want && !strings.HasPrefix(AgentPin, want+"-h") {
		t.Errorf("AgentPin is %s, and go.mod builds %s. Give the new version a new pin; the old queue drains", AgentPin, want)
	}
}
