package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"regexp"
	"strings"

	"github.com/Navaladi2019/TicketingSystem/internal/platform/config"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/logging"
	"github.com/Navaladi2019/TicketingSystem/internal/secret"
	"github.com/Navaladi2019/TicketingSystem/internal/secret/open"
)

// The exit codes.
const (
	exitDone    = 0
	exitError   = 1
	exitRefused = 2
	exitSkipped = 3
	exitFinding = 4
)

// errRefused marks input that is refused before anything is changed.
var errRefused = errors.New("refused")

func refuse(format string, args ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{errRefused}, args...)...)
}

// run executes one command and returns the exit code. It logs to stdout.
func run(ctx context.Context, args []string, lookup config.LookupFunc, stdout io.Writer) int {
	log := logging.New(stdout, config.Log{Level: slog.LevelInfo, Format: config.FormatJSON})
	commands := map[string]func(context.Context, []string, config.LookupFunc, *slog.Logger) (int, error){
		"keygen": keygen, "rekey": rekey, "drop": drop, "status": status,
	}
	name := ""
	if len(args) > 0 {
		name = args[0]
	}
	command, ok := commands[name]
	if !ok {
		log.ErrorContext(ctx, "nava-secrets failed", slog.Any("error", refuse("usage: nava-secrets keygen|rekey|drop|status [flags]")))
		return exitRefused
	}
	log = log.With(slog.String("command", name))
	code, err := command(ctx, args[1:], lookup, log)
	if err == nil {
		return code
	}
	log.ErrorContext(ctx, "nava-secrets failed", slog.Any("error", err))
	if errors.Is(err, errRefused) {
		return exitRefused
	}
	return exitError
}

func rekey(ctx context.Context, args []string, lookup config.LookupFunc, log *slog.Logger) (int, error) {
	fs := newFlags("rekey")
	pairName := fs.String("pair", "", "inbound or outbound")
	to := fs.String("to", "", "file with the new public key")
	expect := fs.String("expect", "", "KEK id of the new public key, typed by the operator")
	if err := parse(fs, args); err != nil {
		return 0, err
	}
	pair, err := parsePair(*pairName)
	if err != nil {
		return 0, err
	}
	if err := checkKEKID("--expect", *expect, pair); err != nil {
		return 0, err
	}
	public, err := secret.ReadPublicFile(*to, pair)
	if err != nil {
		return 0, refuse("--to: %w", err)
	}
	if public.KEKID() != *expect {
		return 0, refuse("--to holds the key %s, not the expected %s", public.KEKID(), *expect)
	}
	private, _ := lookup("NAVA_SECRETS_PRIVATE_FILE")
	if private == "" {
		return 0, refuse("NAVA_SECRETS_PRIVATE_FILE: required")
	}
	opener, err := open.ReadPrivateFile(private, pair)
	if err != nil {
		return 0, refuse("NAVA_SECRETS_PRIVATE_FILE: %w", err)
	}
	pool, err := connect(ctx, lookup)
	if err != nil {
		return 0, err
	}
	defer pool.Close()
	return newRotator(pool, log).rekey(ctx, pair, opener, public)
}

func drop(ctx context.Context, args []string, lookup config.LookupFunc, log *slog.Logger) (int, error) {
	fs := newFlags("drop")
	pairName := fs.String("pair", "", "inbound or outbound")
	old := fs.String("old", "", "KEK id whose wraps are deleted")
	target := fs.String("target", "", "KEK id that a secret must have a wrap under before its old one goes")
	if err := parse(fs, args); err != nil {
		return 0, err
	}
	pair, err := parsePair(*pairName)
	if err != nil {
		return 0, err
	}
	for name, id := range map[string]string{"--old": *old, "--target": *target} {
		if err := checkKEKID(name, id, pair); err != nil {
			return 0, err
		}
	}
	if *old == *target {
		return 0, refuse("--old and --target are the same key")
	}
	pool, err := connect(ctx, lookup)
	if err != nil {
		return 0, err
	}
	defer pool.Close()
	return newRotator(pool, log).drop(ctx, *old, *target)
}

func status(ctx context.Context, args []string, lookup config.LookupFunc, log *slog.Logger) (int, error) {
	fs := newFlags("status")
	var expect list
	fs.Var(&expect, "expect", "KEK id in use; once per pair")
	byTenant := fs.Bool("by-tenant", false, "also list each finding by tenant and kind")
	if err := parse(fs, args); err != nil {
		return 0, err
	}
	expected := map[secret.Pair]string{}
	for _, id := range expect {
		if !kekID.MatchString(id) {
			return 0, refuse("--expect: %q is not a KEK id", id)
		}
		pair := pairOf(id)
		if _, ok := expected[pair]; ok {
			return 0, refuse("--expect names two keys of the pair %s", pair)
		}
		expected[pair] = id
	}
	if len(expected) == 0 {
		return 0, refuse("--expect: required")
	}
	pool, err := connect(ctx, lookup)
	if err != nil {
		return 0, err
	}
	defer pool.Close()
	return report(ctx, pool, log, expected, *byTenant)
}

// list is a flag that may be given more than once.
type list []string

func (l *list) String() string { return strings.Join(*l, ",") }

func (l *list) Set(v string) error {
	*l = append(*l, v)
	return nil
}

func newFlags(name string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(io.Discard) // run logs the error
	return fs
}

func parse(fs *flag.FlagSet, args []string) error {
	if err := fs.Parse(args); err != nil {
		return refuse("%s: %w", fs.Name(), err)
	}
	if fs.NArg() > 0 {
		return refuse("%s: unexpected argument %q", fs.Name(), fs.Arg(0))
	}
	return nil
}

func parsePair(s string) (secret.Pair, error) {
	switch p := secret.Pair(s); p {
	case secret.PairInbound, secret.PairOutbound:
		return p, nil
	}
	return "", refuse("--pair must be %s or %s", secret.PairInbound, secret.PairOutbound)
}

// kekID is the form tenant_secret_key_kek_id_check accepts.
var kekID = regexp.MustCompile(`^(inbound|outbound):[a-z0-9]+:s[0-9]+:[0-9a-f]{32}$`) //nolint:gochecknoglobals // compiled once, read-only

func pairOf(kekID string) secret.Pair {
	pair, _, _ := strings.Cut(kekID, ":")
	return secret.Pair(pair)
}

func checkKEKID(name, id string, pair secret.Pair) error {
	if !kekID.MatchString(id) {
		return refuse("%s: %q is not a KEK id", name, id)
	}
	if pairOf(id) != pair {
		return refuse("%s: the key %s is not of the pair %s", name, id, pair)
	}
	return nil
}
