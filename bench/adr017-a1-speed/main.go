// Command adr017-a1-speed is the Design spike of RFC-059 section 7 (TICK-1919):
// it times lists, counts, saves and the session check with company sharing,
// on the prototype branch TICK-1919/spike-prototype. That branch is never
// merged. How to run it: docs/adr/ADR-017/A1/spikes/speed/README.md on main.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
)

type env struct {
	dsn, platform, out string
	super              *pgx.ConnConfig
	runs, warm         int
	every              bool // every combination of case 6's candidates
	compiled           *metadata.Compiled
	tenant, def        uuid.UUID // the large tenant and its ticket type
}

func main() {
	dsn := flag.String("dsn", os.Getenv("SPIKE_PG_URL"), "superuser URL of the throwaway PostgreSQL")
	out := flag.String("out", "results", "folder for the results")
	runs := flag.Int("runs", 200, "timed runs of each cell")
	warm := flag.Int("warm", 30, "untimed runs before them")
	tickets := flag.Int("tickets", 1000000, "setup: tickets of the large tenant; the other 99 together get as many")
	every := flag.Bool("every", false, "case 6: every combination of the candidates, not only the ones worth it")
	flag.Parse()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := run(ctx, flag.Args(), *dsn, *out, *runs, *warm, *tickets, *every); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, dsn, out string, runs, warm, tickets int, every bool) error {
	const usage = "usage: adr017-a1-speed [flags] setup | case 1..6 | sizes | statistics | pgbouncer | all | report"
	if len(args) == 0 {
		return fmt.Errorf("%s", usage)
	}
	e := &env{dsn: dsn, platform: "nava", out: out, runs: runs, warm: warm, every: every, tenant: tenantID(0)}
	if err := os.MkdirAll(filepath.Join(out, "plans"), 0o755); err != nil {
		return err
	}
	if args[0] == "report" {
		return e.report()
	}
	var err error
	if e.super, err = pgx.ParseConfig(dsn); err != nil {
		return err
	}
	if e.compiled, err = metadata.Compile(ticketDefinition()); err != nil {
		return err
	}
	if args[0] == "setup" {
		return e.setup(ctx, tickets)
	}
	c, err := e.connect(ctx, e.platform, "")
	if err != nil {
		return err
	}
	err = c.QueryRow(ctx, "SELECT def FROM spike_def WHERE tn = 0").Scan(&e.def)
	_ = c.Close(ctx)
	if err != nil {
		return fmt.Errorf("no data (run setup first): %w", err)
	}
	cases := map[string]func(context.Context) error{
		"1": func(ctx context.Context) error { return e.lists(ctx, 1) }, "2": func(ctx context.Context) error { return e.lists(ctx, 2) },
		"3": func(ctx context.Context) error { return e.lists(ctx, 3) }, "4": e.writes, "5": e.readers, "6": e.session, "sizes": e.sizes, "statistics": e.statistics, "pgbouncer": e.pgbouncer,
	}
	var todo []string
	switch {
	case args[0] == "all":
		todo = []string{"sizes", "1", "2", "3", "5", "6", "statistics", "4"} // 4 writes, so it is last
	case args[0] == "sizes", args[0] == "statistics", args[0] == "pgbouncer":
		todo = []string{args[0]}
	case args[0] == "case" && len(args) == 2 && cases[args[1]] != nil:
		todo = []string{args[1]}
	default:
		return fmt.Errorf("%s", usage)
	}
	for _, name := range todo {
		start := time.Now()
		if err := cases[name](ctx); err != nil {
			return fmt.Errorf("case %s: %w", name, err)
		}
		fmt.Printf("== %s done in %.1f s\n", name, time.Since(start).Seconds())
	}
	return nil
}

// save writes one result file, so each case stands alone.
func (e *env) save(name string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(e.out, name+".json"), append(b, '\n'), 0o644)
}

// dist is the distribution of a cell's times, in milliseconds.
type dist struct {
	N             int
	P50, P95, Max float64
	// Noisy flags a cell whose two halves disagree by more than a quarter at
	// p50. It is reported, never a reason to drop the cell.
	Noisy bool
}

func distOf(ds []time.Duration) dist {
	if len(ds) == 0 {
		return dist{}
	}
	at := func(xs []time.Duration, p float64) float64 {
		s := slices.Sorted(slices.Values(xs))
		return float64(s[min(len(s)-1, int(p*float64(len(s))))]) / 1e6
	}
	a, b := at(ds[:max(1, len(ds)/2)], 0.5), at(ds[len(ds)/2:], 0.5)
	return dist{N: len(ds), P50: at(ds, 0.5), P95: at(ds, 0.95), Max: at(ds, 1), Noisy: a > 1.25*b || b > 1.25*a}
}

func (d dist) String() string {
	s := fmt.Sprintf("%.2f / %.2f", d.P50, d.P95)
	if d.Noisy {
		s += " (noisy)"
	}
	return s
}

func verdict(ok bool) string {
	if ok {
		return "pass"
	}
	return "MISS"
}

// report prints what the cases saved, as Markdown.
func (e *env) report() error {
	for _, name := range []string{"setup", "sizes", "case1", "case2", "case3", "case4", "case4-split", "case5", "case6", "case6-stale", "case6-pgbouncer", "statistics"} {
		b, err := os.ReadFile(filepath.Join(e.out, name+".json"))
		if err != nil {
			fmt.Printf("\n### %s\n\nNot run.\n", name)
			continue
		}
		var r result
		if err := json.Unmarshal(b, &r); err != nil {
			return err
		}
		if len(r.Table) == 0 {
			fmt.Printf("\n### %s\n\n```json\n%s```\n", name, b)
			continue
		}
		fmt.Printf("\n### %s\n\n", name)
		for i, row := range r.Table {
			fmt.Println("| " + strings.Join(row, " | ") + " |")
			if i == 0 {
				fmt.Println(strings.Repeat("|---", len(row)) + "|")
			}
		}
		for _, n := range r.Notes {
			fmt.Println("\n" + n)
		}
	}
	return nil
}

// result is one case's file: a table for people, the raw cells beside it.
type result struct {
	Table [][]string
	Notes []string
	Probe any `json:",omitempty"`
	Cells any `json:",omitempty"`
}
