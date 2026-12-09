// Command consoleembed is the copy step of task console:embed (ADR-013 D4,
// TICK-1376). It copies the console's vite output (console/dist) into
// internal/consolebundle/assets, then checks the result the way nava-core does
// at start-up: an index.html with <meta property="csp-nonce">. Until P14-05
// builds a console there is no dist, and the committed placeholder is kept.
//
// Usage: consoleembed [-dist console/dist] [-out internal/consolebundle/assets]
//
//	consoleembed -check-hashed [-dist console/dist]
//
// -check-hashed copies nothing: it fails when any file under <dist>/assets/
// does not match consolebundle's hashed pattern (TICK-1378), the names nava-core
// serves as immutable. A Vite upgrade that changes the hash shape turns red
// here instead of quietly serving every asset no-cache.
package main

import (
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/Navaladi2019/TicketingSystem/internal/consolebundle"
)

func main() {
	os.Exit(realMain(os.Args[1:], os.Stdout, os.Stderr))
}

// realMain is the command: 0 on success, 1 on a build error, 2 on bad flags.
func realMain(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("consoleembed", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dist := fs.String("dist", "console/dist", "the console build output")
	out := fs.String("out", "internal/consolebundle/assets", "the embed directory")
	checkHashed := fs.Bool("check-hashed", false, "only check that every file under <dist>/assets/ carries a content hash")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *checkHashed {
		if err := hashedOnly(*dist, stdout); err != nil {
			fmt.Fprintln(stderr, "console:hashed:", err)
			return 1
		}
		return 0
	}
	if err := run(*dist, *out, stdout); err != nil {
		fmt.Fprintln(stderr, "console:embed:", err)
		return 1
	}
	return 0
}

func run(dist, out string, stdout io.Writer) error {
	if _, err := os.Stat(dist); err == nil {
		if err := replace(dist, out); err != nil {
			return err
		}
		fmt.Fprintln(stdout, "console:embed: copied", dist, "to", out)
	} else if os.IsNotExist(err) {
		fmt.Fprintln(stdout, "console:embed: no", dist, "(P14-05 not built): keeping", out)
	} else {
		return err
	}
	return consolebundle.Check(os.DirFS(out))
}

// hashedOnly fails unless dist has an assets/ directory whose every file name
// carries a content hash.
func hashedOnly(dist string, stdout io.Writer) error {
	bad, err := consolebundle.Unhashed(os.DirFS(dist))
	if err != nil {
		return fmt.Errorf("%s: %w (build the console first)", dist, err)
	}
	if len(bad) > 0 {
		return fmt.Errorf("%s: %d asset(s) without a content hash, which nava-core would serve no-cache: %s", dist, len(bad), strings.Join(bad, ", "))
	}
	fmt.Fprintln(stdout, "console:hashed: every file under", dist+"/assets carries a content hash")
	return nil
}

// replace empties out, then copies dist into it. An invalid dist is refused
// before anything is removed.
func replace(dist, out string) error {
	if err := consolebundle.Check(os.DirFS(dist)); err != nil {
		return fmt.Errorf("%s: %w", dist, err)
	}
	entries, err := os.ReadDir(out)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if err := os.RemoveAll(filepath.Join(out, e.Name())); err != nil {
			return err
		}
	}
	return filepath.WalkDir(dist, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dist, p)
		dst := filepath.Join(out, rel)
		if d.IsDir() {
			return os.MkdirAll(dst, 0o750)
		}
		b, err := os.ReadFile(p) //nolint:gosec // p comes from walking -dist, a build path
		if err != nil {
			return err
		}
		return os.WriteFile(dst, b, 0o600) //nolint:gosec // G703: dst is out joined with a path walked under -dist
	})
}
