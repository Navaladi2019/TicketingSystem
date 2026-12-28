package interp_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.temporal.io/sdk/interceptor"
	"go.temporal.io/sdk/workflow"
)

// The histories the acceptance kits exported from real stacks (TICK-1346).
// They ran on the images of their day, so they replay runs the scenarios of
// `make workflow-record-histories` do not produce, such as one whose worker
// was killed. The same gate holds for them as for historiesDir.

// acceptanceDir holds the kits, one directory each.
var acceptanceDir = filepath.Join("..", "..", "..", "docs", "acceptance") //nolint:gochecknoglobals // a fixed path

// wantAcceptanceHistories names every docs/acceptance/*/history-*.json. A kit
// that saves a new one adds it here.
//
//nolint:gochecknoglobals // the fixed set
var wantAcceptanceHistories = []string{
	"s11a-workflow-interpreter/history-01a195ef-abb8-74ef-a57f-3c86d63e472f.json",
	"s11a-workflow-interpreter/history-01a195f0-0fda-774c-9bc6-ecebe0b8806c.json",
	"s11a-workflow-interpreter/history-01a195f2-a9f5-7ecb-bdff-d4a0e925827c.json",
}

func loadAcceptanceHistories(t *testing.T) []history {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(acceptanceDir, "*", "history-*.json"))
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(paths))
	for _, p := range paths {
		rel, err := filepath.Rel(acceptanceDir, p)
		if err != nil {
			t.Fatal(err)
		}
		names = append(names, filepath.ToSlash(rel))
	}
	if err := compareHistorySet(acceptanceDir, names, wantAcceptanceHistories, "wantAcceptanceHistories"); err != nil {
		t.Fatal(err)
	}
	out := make([]history, 0, len(paths))
	for i, p := range paths {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		// The Temporal UI exports {"history": {"events": [...]}}, the recorder
		// the inner object alone.
		var export struct {
			History json.RawMessage `json:"history"`
		}
		if err := json.Unmarshal(b, &export); err != nil {
			t.Fatalf("%s: %v", names[i], err)
		}
		if len(export.History) > 0 {
			b = export.History
		}
		h, err := parseHistory(names[i], b)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, h)
	}
	return out
}

// TestReplayAcceptanceHistories: every history a kit saved replays against
// today's interpreter, and the gate would notice if one did not: with an extra
// activity before each timer, every one that starts a timer fails.
func TestReplayAcceptanceHistories(t *testing.T) {
	timed := 0
	for _, h := range loadAcceptanceHistories(t) {
		if hasTimer(h.h) {
			timed++
		}
		t.Run(h.name, func(t *testing.T) {
			if err := replay(t, h); err != nil {
				t.Fatalf("%s no longer replays: %v\nSee docs/quality/ci-pipeline.md, \"Changing nava.interpreter\".", h.name, err)
			}
			if hasTimer(h.h) {
				wantNonDeterminism(t, h.name, replay(t, h, &extraActivityBeforeTimer{}))
			}
		})
	}
	if timed == 0 {
		t.Error("no kit history starts a timer; the check proved nothing")
	}
}

// closeUnversioned is the interpreter without the workflow.GetVersion around
// the close of a failed run: the new code runs for every history.
type closeUnversioned struct {
	interceptor.WorkerInterceptorBase
}

func (*closeUnversioned) InterceptWorkflow(_ workflow.Context, next interceptor.WorkflowInboundInterceptor) interceptor.WorkflowInboundInterceptor {
	return &closeUnversionedIn{WorkflowInboundInterceptorBase: interceptor.WorkflowInboundInterceptorBase{Next: next}}
}

type closeUnversionedIn struct {
	interceptor.WorkflowInboundInterceptorBase
}

func (i *closeUnversionedIn) Init(out interceptor.WorkflowOutboundInterceptor) error {
	return i.Next.Init(&closeUnversionedOut{WorkflowOutboundInterceptorBase: interceptor.WorkflowOutboundInterceptorBase{Next: out}})
}

type closeUnversionedOut struct {
	interceptor.WorkflowOutboundInterceptorBase
}

func (o *closeUnversionedOut) GetVersion(ctx workflow.Context, changeID string, minSupported, maxSupported workflow.Version) workflow.Version {
	if changeID == "interp-close-on-failure" {
		return maxSupported
	}
	return o.Next.GetVersion(ctx, changeID, minSupported, maxSupported)
}

// TestFailedHistoriesNeedTheirGetVersion is ADR-024 CI-6: the two runs that
// failed before a failed run closed its row replay today, and without
// GetVersion they do not.
func TestFailedHistoriesNeedTheirGetVersion(t *testing.T) {
	found := 0
	for _, h := range loadHistories(t) {
		if !slices.Contains([]string{"failed-apply.json", "failed-next.json"}, h.name) {
			continue
		}
		found++
		t.Run(h.name, func(t *testing.T) {
			if err := replay(t, h); err != nil {
				t.Fatalf("does not replay: %v", err)
			}
			err := replay(t, h, &closeUnversioned{})
			if err == nil {
				t.Fatal("replays without GetVersion too, so the gate would miss its removal")
			}
			if !strings.Contains(strings.ToLower(err.Error()), "nondetermin") {
				t.Fatalf("without GetVersion: %v, want a non-determinism error", err)
			}
		})
	}
	if found != 2 {
		t.Errorf("found %d of the 2 failed histories", found)
	}
}
