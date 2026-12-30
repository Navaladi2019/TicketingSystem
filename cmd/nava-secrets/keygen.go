package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"strings"

	"github.com/Navaladi2019/TicketingSystem/internal/platform/config"
	"github.com/Navaladi2019/TicketingSystem/internal/secret/open"
)

// keygen writes a new key pair to two files that must not exist yet. Outside
// development it needs the names of two people who each keep an offline copy
// (PLAN-023 D-23-9).
func keygen(ctx context.Context, args []string, lookup config.LookupFunc, log *slog.Logger) (int, error) {
	flags := newFlags("keygen")
	pairName := flags.String("pair", "", "inbound or outbound")
	publicOut := flags.String("public-out", "", "new file for the public key")
	privateOut := flags.String("private-out", "", "new file for the private key")
	var holders list
	flags.Var(&holders, "holder", "who keeps an offline copy; give two")
	if err := parse(flags, args); err != nil {
		return 0, err
	}
	pair, err := parsePair(*pairName)
	if err != nil {
		return 0, err
	}
	if *publicOut == "" || *privateOut == "" {
		return 0, refuse("--public-out and --private-out are required")
	}
	if env, _ := lookup("NAVA_ENV"); env != "dev" && !twoPeople(holders) {
		return 0, refuse("two different --holder names are required")
	}

	public, private, id, err := open.GenerateKey(pair)
	if err != nil {
		return 0, err
	}
	defer clear(private)
	if err := writeNew(*privateOut, private, 0o600); err != nil {
		return 0, err
	}
	if err := writeNew(*publicOut, public, 0o644); err != nil {
		return 0, errors.Join(err, os.Remove(*privateOut)) // half a pair is of no use
	}
	log.InfoContext(ctx, "key pair written", slog.String("pair", string(pair)), slog.String("kek_id", id),
		slog.Any("holders", []string(holders)))
	return exitDone, nil
}

// twoPeople reports whether names holds two different names. Case and outer
// spaces don't make a difference.
func twoPeople(names []string) bool {
	seen := map[string]bool{}
	for _, n := range names {
		if n = strings.ToLower(strings.TrimSpace(n)); n != "" {
			seen[n] = true
		}
	}
	return len(seen) >= 2
}

// writeNew creates a file and never overwrites one. It removes a file that it
// couldn't finish.
func writeNew(path string, data []byte, mode os.FileMode) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode) //nolint:gosec // G304: the operator names the path
	if errors.Is(err, fs.ErrExist) {
		return refuse("%s exists already", path)
	}
	if err != nil {
		return fmt.Errorf("write key file: %w", err)
	}
	_, err = f.Write(data)
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		return fmt.Errorf("write key file: %w", errors.Join(err, os.Remove(path)))
	}
	return nil
}
