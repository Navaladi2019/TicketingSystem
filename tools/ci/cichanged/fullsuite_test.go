package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TICK-638: scripts/ci/full-suite.sh (make check-full-suite, the ci
// workflow's full-suite job on a pull request into a story branch) fails
// unless every suite job succeeded: a skipped job is not green. TICK-695: the
// one exception is temporal-server, skipped because the changes job found the
// module unchanged (TEMPORAL_SERVER=false). TICK-827: likewise sdk, skipped
// because the changes job found neither the API nor the SDK changed
// (SDK=false). TICK-832: likewise widget (WIDGET=false).
func TestFullSuite(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh on PATH")
	}
	root, err := git("rev-parse", "--show-toplevel")
	if err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(strings.TrimSpace(root), "scripts", "ci", "full-suite.sh")
	green := "changes=success lint=success unit=success temporal-server=success agent-temporal=success integration=success integration-solo=success isolation=success commit-check-budget=success stack=success stack-stories=success coverage=success sdk=success widget=success console=success"
	tsrv := func(result string) string {
		return strings.Replace(green, "temporal-server=success", "temporal-server="+result, 1)
	}
	for _, tc := range []struct {
		name    string
		results string
		tsrv    string // needs.changes.outputs.temporal_server
		ok      bool
	}{
		{"every job succeeded", green, "true", true},
		{"a skipped job", strings.Replace(green, "stack=success", "stack=skipped", 1), "", false},
		{"a failed job", strings.Replace(green, "unit=success", "unit=failure", 1), "", false},
		{"a cancelled job", strings.Replace(green, "coverage=success", "coverage=cancelled", 1), "", false},
		{"a missing job", strings.Replace(green, " integration=success", "", 1), "", false},
		{"integration-solo failed (TICK-1228)", strings.Replace(green, "integration-solo=success", "integration-solo=failure", 1), "", false},
		{"no results", "", "", false},
		{"temporal-server skipped, module unchanged", tsrv("skipped"), "false", true},
		{"temporal-server skipped, module changed", tsrv("skipped"), "true", false},
		{"temporal-server skipped, no decision", tsrv("skipped"), "", false},
		{"temporal-server failed, module unchanged", tsrv("failure"), "false", false},
		{"temporal-server cancelled, module unchanged", tsrv("cancelled"), "false", false},
		{"another job skipped, module unchanged", strings.Replace(green, "stack=success", "stack=skipped", 1), "false", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cmd := exec.CommandContext(context.Background(), sh, script)
			cmd.Env = append(os.Environ(), "RESULTS="+tc.results, "TEMPORAL_SERVER="+tc.tsrv, "SDK=true", "WIDGET=true", "FULL=true")
			out, err := cmd.CombinedOutput()
			if tc.ok && err != nil {
				t.Fatalf("want success, got %v\n%s", err, out)
			}
			if !tc.ok && err == nil {
				t.Fatalf("want failure, got success\n%s", out)
			}
		})
	}
}

// TICK-827: sdk may be skipped only when the changes job found neither the
// API nor the SDK changed (SDK=false); that never excuses another job.
func TestFullSuiteSDK(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh on PATH")
	}
	root, err := git("rev-parse", "--show-toplevel")
	if err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(strings.TrimSpace(root), "scripts", "ci", "full-suite.sh")
	green := "changes=success lint=success unit=success temporal-server=success agent-temporal=success integration=success integration-solo=success isolation=success commit-check-budget=success stack=success stack-stories=success coverage=success sdk=success widget=success console=success"
	with := func(job, result string) string {
		return strings.Replace(green, job+"=success", job+"="+result, 1)
	}
	for _, tc := range []struct {
		name    string
		results string
		sdk     string // needs.changes.outputs.sdk
		tsrv    string // needs.changes.outputs.temporal_server
		ok      bool
	}{
		{"sdk succeeded", green, "true", "true", true},
		{"sdk skipped, API and SDK unchanged", with("sdk", "skipped"), "false", "true", true},
		{"sdk skipped, API or SDK changed", with("sdk", "skipped"), "true", "true", false},
		{"sdk skipped, no decision", with("sdk", "skipped"), "", "true", false},
		{"sdk failed, API and SDK unchanged", with("sdk", "failure"), "false", "true", false},
		{"sdk cancelled, API and SDK unchanged", with("sdk", "cancelled"), "false", "true", false},
		{"sdk missing", strings.Replace(green, " sdk=success", "", 1), "false", "true", false},
		{"both skipped, both unchanged", strings.Replace(with("temporal-server", "skipped"), "sdk=success", "sdk=skipped", 1), "false", "false", true},
		{"another job skipped, sdk unchanged", with("stack", "skipped"), "false", "true", false},
		{"temporal-server skipped, only sdk unchanged", with("temporal-server", "skipped"), "false", "true", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cmd := exec.CommandContext(context.Background(), sh, script)
			cmd.Env = append(os.Environ(), "RESULTS="+tc.results, "TEMPORAL_SERVER="+tc.tsrv, "SDK="+tc.sdk, "WIDGET=true", "FULL=true")
			out, err := cmd.CombinedOutput()
			if tc.ok && err != nil {
				t.Fatalf("want success, got %v\n%s", err, out)
			}
			if !tc.ok && err == nil {
				t.Fatalf("want failure, got success\n%s", out)
			}
		})
	}
}

// TICK-1003: the isolation job runs on a full run only, so it may be skipped
// when the run is a fast one (FULL=false, needs.changes.outputs.full); that
// never excuses another job, nor a failed or cancelled isolation.
func TestFullSuiteIsolation(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh on PATH")
	}
	root, err := git("rev-parse", "--show-toplevel")
	if err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(strings.TrimSpace(root), "scripts", "ci", "full-suite.sh")
	green := "changes=success lint=success unit=success temporal-server=success agent-temporal=success integration=success integration-solo=success isolation=success commit-check-budget=success stack=success stack-stories=success coverage=success sdk=success widget=success console=success"
	with := func(job, result string) string {
		return strings.Replace(green, job+"="+"success", job+"="+result, 1)
	}
	for _, tc := range []struct {
		name    string
		results string
		full    string // needs.changes.outputs.full
		ok      bool
	}{
		{"isolation succeeded, full run", green, "true", true},
		{"isolation succeeded, fast run", green, "false", true},
		{"isolation skipped, fast run", with("isolation", "skipped"), "false", true},
		{"isolation skipped, full run", with("isolation", "skipped"), "true", false},
		{"isolation skipped, no decision", with("isolation", "skipped"), "", false},
		{"isolation failed, fast run", with("isolation", "failure"), "false", false},
		{"isolation cancelled, fast run", with("isolation", "cancelled"), "false", false},
		{"isolation missing, fast run", strings.Replace(green, " isolation=success", "", 1), "false", false},
		{"integration skipped, fast run", with("integration", "skipped"), "false", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cmd := exec.CommandContext(context.Background(), sh, script)
			cmd.Env = append(os.Environ(), "RESULTS="+tc.results, "TEMPORAL_SERVER=true", "SDK=true", "WIDGET=true", "FULL="+tc.full)
			out, err := cmd.CombinedOutput()
			if tc.ok && err != nil {
				t.Fatalf("want success, got %v\n%s", err, out)
			}
			if !tc.ok && err == nil {
				t.Fatalf("want failure, got success\n%s", out)
			}
		})
	}
}

// TICK-832: widget may be skipped only when the changes job found neither
// widget/ nor sdk/ts changed (WIDGET=false); that never excuses another job.
func TestFullSuiteWidget(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh on PATH")
	}
	root, err := git("rev-parse", "--show-toplevel")
	if err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(strings.TrimSpace(root), "scripts", "ci", "full-suite.sh")
	green := "changes=success lint=success unit=success temporal-server=success agent-temporal=success integration=success integration-solo=success isolation=success commit-check-budget=success stack=success stack-stories=success coverage=success sdk=success widget=success console=success"
	with := func(job, result string) string {
		return strings.Replace(green, job+"=success", job+"="+result, 1)
	}
	for _, tc := range []struct {
		name    string
		results string
		widget  string // needs.changes.outputs.widget
		ok      bool
	}{
		{"widget succeeded", green, "true", true},
		{"widget skipped, widget and sdk/ts unchanged", with("widget", "skipped"), "false", true},
		{"widget skipped, widget or sdk/ts changed", with("widget", "skipped"), "true", false},
		{"widget skipped, no decision", with("widget", "skipped"), "", false},
		{"widget failed, unchanged", with("widget", "failure"), "false", false},
		{"widget cancelled, unchanged", with("widget", "cancelled"), "false", false},
		{"widget missing", strings.Replace(green, " widget=success", "", 1), "false", false},
		{"another job skipped, widget unchanged", with("stack", "skipped"), "false", false},
		// TICK-1378: console runs on the widget rule, so it may be skipped exactly when widget may.
		{"console skipped, frontend unchanged", strings.Replace(with("widget", "skipped"), "console=success", "console=skipped", 1), "false", true},
		{"console skipped, frontend changed", with("console", "skipped"), "true", false},
		{"console failed, unchanged", with("console", "failure"), "false", false},
		{"console missing", strings.Replace(green, " console=success", "", 1), "true", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cmd := exec.CommandContext(context.Background(), sh, script)
			cmd.Env = append(os.Environ(), "RESULTS="+tc.results, "TEMPORAL_SERVER=true", "SDK=true", "WIDGET="+tc.widget, "FULL=true")
			out, err := cmd.CombinedOutput()
			if tc.ok && err != nil {
				t.Fatalf("want success, got %v\n%s", err, out)
			}
			if !tc.ok && err == nil {
				t.Fatalf("want failure, got success\n%s", out)
			}
		})
	}
}

// TICK-1979: stack-stories may be skipped only when the changes job decided
// that this run needs no story cases (STACK_STORIES=false, a fast run).
func TestFullSuiteStackStories(t *testing.T) {
	const others = "changes=success lint=success unit=success temporal-server=success agent-temporal=success integration=success integration-solo=success isolation=success commit-check-budget=success stack=success coverage=success sdk=success widget=success console=success"
	for _, tc := range []struct {
		result, need string
		ok           bool
	}{
		{" stack-stories=success", "true", true},
		{" stack-stories=skipped", "false", true},
		{" stack-stories=skipped", "true", false},
		{" stack-stories=skipped", "", false},
		{" stack-stories=failure", "false", false},
		{" stack-stories=cancelled", "true", false},
		{"", "false", false},
	} {
		out, ok := runScript(t, "full-suite.sh", "RESULTS="+others+tc.result, "STACK_STORIES="+tc.need, "TEMPORAL_SERVER=true", "SDK=true", "WIDGET=true", "FULL=true")
		if ok != tc.ok {
			t.Errorf("%q, STACK_STORIES=%q: success %v, want %v\n%s", tc.result, tc.need, ok, tc.ok, out)
		}
	}
}

// TICK-1979: the required check named stack is the stack-verdict job. It
// passes only when both stack jobs did what the changes job decided.
func TestStackVerdict(t *testing.T) {
	for _, tc := range []struct {
		name                                     string
		changes, need, needStories, main, second string
		ok                                       bool
	}{
		{"full run, both green", "success", "true", "true", "success", "success", true},
		{"fast run", "success", "true", "false", "success", "skipped", true},
		{"nothing to run", "success", "false", "false", "skipped", "skipped", true},
		{"stack failed", "success", "true", "true", "failure", "success", false},
		{"stack cancelled", "success", "true", "false", "cancelled", "skipped", false},
		{"stack wrongly skipped", "success", "true", "false", "skipped", "skipped", false},
		{"stories failed", "success", "true", "true", "success", "failure", false},
		{"stories cancelled", "success", "true", "true", "success", "cancelled", false},
		{"stories wrongly skipped", "success", "true", "true", "success", "skipped", false},
		{"stories failed in a run that needs none", "success", "true", "false", "success", "failure", false},
		{"changes failed", "failure", "", "", "skipped", "skipped", false},
		{"no decision", "success", "", "", "skipped", "skipped", false},
		{"nothing passed", "", "", "", "", "", false},
	} {
		out, ok := runScript(t, "stack-verdict.sh", "CHANGES="+tc.changes, "NEED_STACK="+tc.need, "NEED_STORIES="+tc.needStories, "STACK="+tc.main, "STORIES="+tc.second)
		if ok != tc.ok {
			t.Errorf("%s: success %v, want %v\n%s", tc.name, ok, tc.ok, out)
		}
	}
}

// runScript runs scripts/ci/<name> with env; it returns the output and
// whether the script succeeded.
func runScript(t *testing.T, name string, env ...string) (string, bool) {
	t.Helper()
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh on PATH")
	}
	root, err := git("rev-parse", "--show-toplevel")
	if err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(strings.TrimSpace(root), "scripts", "ci", name)
	if _, err := os.Stat(script); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), sh, script)
	cmd.Env = append(os.Environ(), env...)
	out, err := cmd.CombinedOutput()
	return string(out), err == nil
}
