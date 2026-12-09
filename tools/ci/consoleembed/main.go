// Command consoleembed is the copy step of task console:embed (ADR-013 D4,
// TICK-1376). It copies the console's vite output (console/dist) into
// internal/consolebundle/assets, then checks the result the way nava-core does
// at start-up: an index.html with <meta property="csp-nonce">. Until P14-05
// builds a console there is no dist, and the committed placeholder is kept.
//
// Usage: consoleembed [-dist console/dist] [-out internal/consolebundle/assets]
package main

import (
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/Navaladi2019/TicketingSystem/internal/consolebundle"
)

func main() {
	dist := flag.String("dist", "console/dist", "the console build output")
	out := flag.String("out", "internal/consolebundle/assets", "the embed directory")
	flag.Parse()
	if err := run(*dist, *out, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "console:embed:", err)
		os.Exit(1)
	}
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
