package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// widgetChanged runs this checkout's scripts/ci/widget-changed.sh (the recipe
// of make ci-widget-changed) in dir with env, and returns the GITHUB_OUTPUT it
// wrote.
func widgetChanged(t *testing.T, dir, base string, env ...string) string {
	t.Helper()
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh on PATH")
	}
	root, err := git("rev-parse", "--show-toplevel")
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "github-output")
	script := filepath.Join(strings.TrimSpace(root), "scripts", "ci", "widget-changed.sh")
	cmd := exec.CommandContext(context.Background(), sh, script)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), append([]string{"BASE=" + base, "GITHUB_OUTPUT=" + out, "CI_ALL=", "CI_FULL=", "CI_LINT_ONLY=", "PUSH_BEFORE="}, env...)...)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	if _, err := cmd.Output(); err != nil {
		t.Fatalf("widget-changed.sh: %v\n%s", err, stderr.String())
	}
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(b))
}

// TICK-836 (from the TICK-832 review; RFC-017 CI-E9, CI-E13): the widget job
// runs when widget/, sdk/ts/ (the widget builds on it), make/widget.mk, its
// script or ci.yml changed. A wrong false skips the job, and full-suite
// accepts that skip (WIDGET=false), so the browser and CSP checks would go
// silently unrun. A full run always runs it, a pull request without ci:run
// never does, and on a push to main the push's own commits decide.
func TestWidgetChanged(t *testing.T) {
	t.Parallel()
	dir, base := stagesClone(t)
	const yes, no = "widget=true", "widget=false"
	push := []string{"CI_ALL=1", "PUSH_BEFORE=" + base}
	lintOnly := []string{"CI_LINT_ONLY=1"}
	appendTo := func(f string) func(string) {
		return func(dir string) {
			appendLine(t, filepath.Join(dir, filepath.FromSlash(f)), "// TICK-836 test change.")
		}
	}
	type check struct {
		env  []string
		want string
	}
	pr := func(want string) []check { return []check{{nil, want}} }
	for _, c := range []struct {
		name   string
		edit   func(dir string)
		checks []check
	}{
		{"an unrelated change", appendTo("cmd/nava-core/main.go"), []check{
			{nil, no},
			{[]string{"CI_FULL=1"}, yes},
			{[]string{"CI_FULL=1", "CI_LINT_ONLY=1"}, yes},
			{[]string{"CI_ALL=1"}, yes},
			{push, no},
			{[]string{"CI_ALL=1", "PUSH_BEFORE=0000000000000000000000000000000000000000"}, yes},
			{[]string{"CI_ALL=1", "PUSH_BEFORE=1111111111111111111111111111111111111111"}, yes},
		}},
		{"a change under widget/", appendTo("widget/src/element.ts"), []check{{nil, yes}, {push, yes}, {lintOnly, no}}},
		{"the widget's e2e tests", appendTo("widget/e2e/server.mjs"), pr(yes)},
		// TICK-838: the cross-origin Playwright run serves the sample host app.
		{"the sample host app", appendTo("examples/host-app/host.js"), pr(yes)},
		{"another example", appendTo("examples/sdk-node/README.md"), pr(no)},
		{"a change under sdk/ts/", appendTo("sdk/ts/src/client.ts"), []check{{nil, yes}, {push, yes}, {lintOnly, no}}},
		// TICK-1383: the console job must run on a token change: token colours decide its contrast checks.
		{"the design tokens", appendTo("tokens/src/nava.tokens.json"), pr(yes)},
		{"make/widget.mk", appendTo("make/widget.mk"), pr(yes)},
		{"the script", appendTo("scripts/ci/widget-changed.sh"), pr(yes)},
		{"ci.yml", appendTo(".github/workflows/ci.yml"), pr(yes)},
		{"an API source, not the SDK", appendTo("api/openapi.yaml"), pr(no)},
		// TICK-1378: the console job runs on this rule; its HAR contract reads the bundled spec, and
		// its hashed-asset and embed checks run consolebundle and consoleembed.
		{"the bundled OpenAPI spec (the console's HAR contract)", appendTo("api/openapi.bundled.yaml"), pr(yes)},
		{"the console's session module", appendTo("console/src/auth/session.ts"), pr(yes)},
		{"internal/consolebundle", appendTo("internal/consolebundle/consolebundle.go"), pr(yes)},
		{"tools/ci/consoleembed", appendTo("tools/ci/consoleembed/main.go"), pr(yes)},
		// TICK-1498 (ADR-016 D11): the console job builds and embeds the operator web app too.
		{"the operator web app", appendTo("operator-console/index.html"), pr(yes)},
		{"another make fragment", appendTo("make/sdk.mk"), pr(no)},
		{"documentation", appendTo("docs/pins.md"), pr(no)},
	} {
		stagesChange(t, dir, base, c.edit)
		for _, k := range c.checks {
			if got := widgetChanged(t, dir, base, k.env...); got != k.want {
				t.Errorf("%s %v: %s, want %s", c.name, k.env, got, k.want)
			}
		}
	}
}

// TICK-836: a pull request into a TICK-* story branch diffs against the story
// branch, so the story's own widget work does not run the job for a later
// task PR that leaves the widget and the SDK alone. The story -> main PR
// still runs it.
func TestWidgetChangedStoryPR(t *testing.T) {
	t.Parallel()
	dir, base := stagesClone(t)
	const yes, no = "widget=true", "widget=false"

	stagesChange(t, dir, base, func(dir string) {
		appendLine(t, filepath.Join(dir, "widget", "src", "element.ts"), "")
	})
	gitIn(t, dir, "branch", "-f", "story", "HEAD")
	story, err := git("-C", dir, "rev-parse", "story")
	if err != nil {
		t.Fatal(err)
	}
	story = strings.TrimSpace(story)

	for _, c := range []struct {
		name, file, want string
	}{
		{"task PR without a widget or SDK change", "cmd/nava-core/main.go", no},
		{"task PR with a widget change", "widget/src/views.ts", yes},
		{"task PR with an SDK change", "sdk/ts/src/index.ts", yes},
	} {
		stagesChange(t, dir, story, func(dir string) {
			appendLine(t, filepath.Join(dir, filepath.FromSlash(c.file)), "// TICK-836 task change.")
		})
		if got := widgetChanged(t, dir, "story"); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}

	stagesChange(t, dir, story, func(dir string) {
		appendLine(t, filepath.Join(dir, "cmd", "nava-core", "main.go"), "// TICK-836 task change.")
	})
	if got := widgetChanged(t, dir, base); got != yes {
		t.Errorf("story -> main PR: %s, want %s", got, yes)
	}
}
