// Command nava-themecheck re-runs the theme contrast check over stored tenant
// themes against the current @nava/tokens defaults (ADR-007-A2 § Theme, TA-C6).
// A change to a default colour can leave a theme that passed on save below a
// contrast pair; the release must not ship until that is fixed.
//
// Usage: nava-themecheck --themes <dump.json>
//
// The dump is a JSON array of {"tenant": "<id or name>", "theme": {"light": {...}, "dark": {...}}}.
// Exit 0 when every theme passes, 1 when a theme fails (each failing tenant and
// pair is named on stderr), 2 on usage or unreadable input. Colour values are
// never printed.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/Navaladi2019/TicketingSystem/internal/tenantsettings/theme"
)

type entry struct {
	Tenant string          `json:"tenant"`
	Theme  json.RawMessage `json:"theme"`
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("nava-themecheck", flag.ContinueOnError)
	fs.SetOutput(stderr)
	path := fs.String("themes", "", "path of the JSON dump of stored themes")
	if err := fs.Parse(args); err != nil || *path == "" || fs.NArg() != 0 {
		fmt.Fprintln(stderr, "usage: nava-themecheck --themes <dump.json>")
		return 2
	}
	raw, err := os.ReadFile(*path)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	var entries []entry
	if err := json.Unmarshal(raw, &entries); err != nil {
		fmt.Fprintln(stderr, "nava-themecheck: the dump is not a JSON array of {tenant, theme}:", err)
		return 2
	}
	failed := 0
	for i, e := range entries {
		if e.Tenant == "" {
			fmt.Fprintf(stderr, "nava-themecheck: entry %d has no tenant\n", i)
			return 2
		}
		t, ierr := theme.Parse(e.Theme)
		if ierr != nil {
			// A stored theme passed the grammar when it was saved; one that no
			// longer does means the grammar narrowed, which also blocks the release.
			fmt.Fprintf(stderr, "tenant %s: theme no longer valid: %s %s %s\n", e.Tenant, ierr.Mode, ierr.Token, ierr.Reason)
			failed++
			continue
		}
		for _, f := range theme.Contrast(t) {
			fmt.Fprintf(stderr, "tenant %s: %s pair %s ratio %.2f, needs %.1f\n", e.Tenant, f.Mode, f.Pair, f.Ratio, f.Required)
			failed++
		}
	}
	if failed > 0 {
		fmt.Fprintf(stderr, "nava-themecheck: %d failure(s) in %d theme(s)\n", failed, len(entries))
		return 1
	}
	fmt.Fprintf(stdout, "nava-themecheck: %d theme(s) pass\n", len(entries))
	return 0
}
