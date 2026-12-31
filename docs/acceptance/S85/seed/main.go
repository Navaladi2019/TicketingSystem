// Command seed plays the parts of the S85 kit that no service plays yet: it
// stores customers' secrets, and reads and replaces them while an operator
// changes the master keys (TICK-1668). It runs on the operator's machine with the
// private keys. It isn't in cmd/ and is in no image.
//
//	seed put  -tenants A,B -count N       store N marker secrets per tenant and kind
//	seed loop -tenants A,B -stop FILE     load and open them, and replace a third, until FILE exists
//	seed renew -tenants A,B [-kind K]     replace each one once, as a customer who enters it again
//	seed open -tenants A,B [-expect ok|unavailable] [-kind K] [-locked N] [-corrupt N]
//	                                      load and open each one once; N of them have no
//	                                      wrap, or a wrap that isn't one
//	seed scan FILE...                     fail if a marker value is in a file
//
// S85_APP_DATABASE_URL connects as nava_app, for the writes, and
// S85_READER_DATABASE_URL as the kit-only role, for the loads. -keys is the folder
// with the four key files; they are read again for every operation, as a service
// reads them when it restarts. No output holds a value. Exit codes: 0 every call
// did what was expected, 1 at least one didn't, 2 wrong usage.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Navaladi2019/TicketingSystem/internal/secret"
)

var errUsage = errors.New("usage: seed put|loop|renew|open|scan [flags]; see the package comment")

func main() {
	err := run(context.Background(), os.Args[1:], os.Getenv, os.Stdout)
	switch {
	case errors.Is(err, errUsage):
		fmt.Fprintln(os.Stderr, "seed:", err)
		os.Exit(2)
	case err != nil:
		fmt.Fprintln(os.Stderr, "seed:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, getenv func(string) string, out io.Writer) error {
	if len(args) == 0 {
		return errUsage
	}
	command := args[0]
	fs := flag.NewFlagSet(command, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	tenantList := fs.String("tenants", "", "tenant ids, separated by commas")
	keys := fs.String("keys", "deploy/compose/secret-keys", "folder with the key files")
	count := fs.Int("count", 3, "secrets per tenant and kind")
	stop := fs.String("stop", "", "loop ends once this file exists")
	limit := fs.Duration("limit", 30*time.Minute, "loop fails after this time")
	expect := fs.String("expect", "ok", "ok or unavailable")
	kind := fs.String("kind", "", "only secrets of this kind")
	locked := fs.Int("locked", 0, "with -expect ok: exactly so many secrets have no wrap")
	corrupt := fs.Int("corrupt", 0, "with -expect ok: exactly so many secrets have a damaged wrap")
	if err := fs.Parse(args[1:]); err != nil {
		return fmt.Errorf("%w: %w", errUsage, err)
	}
	if command == "scan" {
		return scan(fs.Args(), out)
	}
	tenants, err := parseTenants(*tenantList)
	if err != nil || fs.NArg() > 0 {
		return fmt.Errorf("%w: -tenants needs tenant ids", errUsage)
	}
	kinds := secret.Kinds()
	if *kind != "" {
		if _, ok := secret.Kind(*kind).Pair(); !ok {
			return fmt.Errorf("%w: -kind %q", errUsage, *kind)
		}
		kinds = []secret.Kind{secret.Kind(*kind)}
	}
	s := &store{keys: *keys}
	reader, err := connect(ctx, getenv("S85_READER_DATABASE_URL"))
	if err != nil {
		return fmt.Errorf("S85_READER_DATABASE_URL: %w", err)
	}
	defer reader.Close()
	s.reader = reader
	if command == "open" {
		if *expect != "ok" && *expect != "unavailable" {
			return fmt.Errorf("%w: -expect %q", errUsage, *expect)
		}
		return s.openAll(ctx, tenants, kinds, *expect == "ok", *locked, *corrupt, out)
	}
	app, err := connect(ctx, getenv("S85_APP_DATABASE_URL"))
	if err != nil {
		return fmt.Errorf("S85_APP_DATABASE_URL: %w", err)
	}
	defer app.Close()
	s.app = app
	switch {
	case command == "put" && *count > 0:
		return s.putAll(ctx, tenants, kinds, *count, out)
	case command == "renew":
		return s.renewAll(ctx, tenants, kinds, out)
	case command == "loop" && *stop != "":
		ctx, cancel := context.WithTimeout(ctx, *limit)
		defer cancel()
		return s.loop(ctx, tenants, kinds, *stop, out)
	}
	return errUsage
}

func parseTenants(list string) ([]uuid.UUID, error) {
	var out []uuid.UUID
	for s := range strings.SplitSeq(list, ",") {
		id, err := uuid.Parse(strings.TrimSpace(s))
		if err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, nil
}

// connect never puts the URL, which holds a password, in an error.
func connect(ctx context.Context, url string) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil || url == "" {
		return nil, errors.New("not set, or not a PostgreSQL connection string")
	}
	cfg.MaxConns = 8
	cfg.ConnConfig.DefaultQueryExecMode = pgx.QueryExecModeExec
	return pgxpool.NewWithConfig(ctx, cfg)
}
