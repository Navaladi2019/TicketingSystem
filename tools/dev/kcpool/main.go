package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"time"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	os.Exit(cli(ctx, os.Args[1:], os.Environ(), os.Stdout, os.Stderr))
}

func envInt(environ []string, name string, def int) int {
	for _, kv := range environ {
		if v, ok := cutEnv(kv, name); ok {
			if n, err := strconv.Atoi(v); err == nil && n >= 0 {
				return n
			}
		}
	}
	return def
}

func envString(environ []string, name, def string) string {
	for _, kv := range environ {
		if v, ok := cutEnv(kv, name); ok && v != "" {
			return v
		}
	}
	return def
}

func cutEnv(kv, name string) (string, bool) {
	if len(kv) > len(name) && kv[:len(name)] == name && kv[len(name)] == '=' {
		return kv[len(name)+1:], true
	}
	return "", false
}

// settings reads the allocator's settings from the environment.
func settings(environ []string) Settings {
	kc := envInt(environ, "KCPOOL_KC_CAP", 3)
	ttl, err := time.ParseDuration(envString(environ, "KCPOOL_LEASE_TTL", "12h"))
	if err != nil || ttl <= 0 {
		ttl = 12 * time.Hour
	}
	return Settings{KCCap: kc, KCCapMain: envInt(environ, "KCPOOL_KC_CAP_MAIN", 2), LeaseTTL: ttl}
}

func cli(ctx context.Context, args []string, environ []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("kcpool", flag.ContinueOnError)
	fs.SetOutput(stderr)
	purge := fs.Bool("purge", false, "down: also remove the local stack's volumes")
	if len(args) == 0 {
		_, _ = fmt.Fprintln(stderr, "usage: kcpool up <task-id> | down <task-id> [-purge] | status")
		return 2
	}
	verb, rest := args[0], args[1:]
	if err := fs.Parse(rest); err != nil {
		return 2
	}
	home, err := os.UserHomeDir()
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 1
	}
	root, err := os.Getwd()
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 1
	}
	stateDir := filepath.Join(home, ".nava")
	ib := newInstabox(environ)
	nops := netOps{}
	app := &App{
		Store: Store{Path: envString(environ, "KCPOOL_STATE", filepath.Join(stateDir, "kc-leases.json")), Now: time.Now,
			Wait: 15 * time.Minute, StaleAfter: 20 * time.Minute, Poll: time.Second},
		Set: settings(environ), Accounts: accountKeys(environ),
		Cloud: ib, Host: hostMachines{ib: ib, root: root, env: environ}, Fwd: forwarder{ib: ib, logDir: stateDir, net: nops}, Net: nops,
		Root: root, Out: stdout, Now: time.Now, Grace: 15 * time.Minute, HealthWait: 10 * time.Minute, BoxNamePrefix: "nava-dev-",
		Sleep: func(ctx context.Context, d time.Duration) error {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(d):
				return nil
			}
		},
	}
	task := fs.Arg(0)
	switch verb {
	case "up":
		_, err = app.Up(ctx, task)
	case "down":
		err = app.Down(ctx, task, *purge)
	case "status":
		err = app.Status(ctx)
	default:
		_, _ = fmt.Fprintf(stderr, "kcpool: unknown command %q\n", verb)
		return 2
	}
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "kcpool:", ib.scrub(err.Error()))
		return 1
	}
	return 0
}

// Status lists the leases.
func (a *App) Status(_ context.Context) error {
	st, err := a.Store.Load()
	if err != nil {
		return err
	}
	for _, l := range st.Leases {
		a.logf("%-12s %-4s %-18s localhost:%d (box :%d) forward pid %d, since %s",
			l.Holder, l.Kind, placeName(l), l.HTTPPort, l.BoxHTTPPort, l.ForwardPID, l.Created.Format(time.RFC3339))
	}
	if len(st.Leases) == 0 {
		a.logf("no leases")
	}
	return nil
}
