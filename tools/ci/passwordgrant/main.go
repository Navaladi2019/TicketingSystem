// Command passwordgrant fails when a tracked file asks for a password grant on
// the browser client nava-web (PLAN-014 D-14-7, ADR-013 D3). Tests and kits use
// the dev-only client nava-test. Run it from the repository root.
//
// It reads text only: "nava-web" within three lines of a password grant. A
// client id passed through a variable is not seen; the realm refuses it anyway.
package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"strings"
)

const window = 3

var grant = regexp.MustCompile(`grant_type["'\x60]?\}?\s*[=:,]\s*[\[{]?\s*["'\x60]?password\b|"grant_type",\s*"password"`)

// skipped holds recorded evidence, design history, and the files that name the
// refused request on purpose.
var skipped = regexp.MustCompile(`^(docs/adr/|docs/delivery/|scratch/|tools/ci/passwordgrant/|internal/identitystack/console_signin_test\.go$)|^docs/acceptance/.*(evidence|transcript|-run\.txt)|\.html$|^docs/handbook/assets/`)

// find returns the 1-based lines of the password grants near "nava-web".
func find(content string) []int {
	lines := strings.Split(content, "\n")
	var out []int
	for i, l := range lines {
		if grant.MatchString(l) && strings.Contains(strings.Join(lines[max(0, i-window):min(len(lines), i+window+1)], "\n"), "nava-web") {
			out = append(out, i+1)
		}
	}
	return out
}

func check(files []string, read func(string) ([]byte, error), w io.Writer) (bad int) {
	for _, f := range files {
		if f == "" || skipped.MatchString(f) {
			continue
		}
		b, err := read(f)
		if err != nil || bytes.IndexByte(b, 0) >= 0 { // deleted or binary
			continue
		}
		for _, n := range find(string(b)) {
			_, _ = fmt.Fprintf(w, "%s:%d: password grant on nava-web; use nava-test\n", f, n)
			bad++
		}
	}
	return bad
}

func main() {
	out, err := exec.CommandContext(context.Background(), "git", "ls-files", "-z", "--cached", "--others", "--exclude-standard").Output()
	if err != nil {
		fmt.Fprintln(os.Stderr, "passwordgrant: git ls-files:", err)
		os.Exit(1)
	}
	if check(strings.Split(string(out), "\x00"), os.ReadFile, os.Stderr) > 0 {
		os.Exit(1)
	}
}
