package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// instabox runs the InstaBox CLI for one account. The key is read from the
// environment only, handed to the child process through its environment, and
// removed from anything printed.
type instabox struct {
	cli     []string // the command line, e.g. ["instabox"] or ["npx","--yes","instabox@latest"]
	environ []string
}

// newInstabox resolves the CLI: KCPOOL_INSTABOX, else instabox on the PATH,
// else npx.
func newInstabox(environ []string) *instabox {
	cli := []string{"npx", "--yes", "instabox@latest"}
	for _, kv := range environ {
		if v, ok := strings.CutPrefix(kv, "KCPOOL_INSTABOX="); ok && strings.TrimSpace(v) != "" {
			return &instabox{cli: strings.Fields(v), environ: environ}
		}
	}
	if p, err := exec.LookPath("instabox"); err == nil {
		cli = []string{p}
	}
	return &instabox{cli: cli, environ: environ}
}

func (ib *instabox) key(account int) string {
	prefix := keyEnv(account) + "="
	for _, kv := range ib.environ {
		if v, ok := strings.CutPrefix(kv, prefix); ok {
			return v
		}
	}
	return ""
}

// childEnv is the environment for one account: its key as INSTABOX_API_KEY and
// no other account's key.
func (ib *instabox) childEnv(account int) []string {
	var out []string
	for _, kv := range ib.environ {
		if strings.HasPrefix(kv, "INSTABOX_API_KEY") {
			continue
		}
		out = append(out, kv)
	}
	return append(out, "INSTABOX_API_KEY="+ib.key(account), "INSTABOX_NO_TELEMETRY=1")
}

// scrub removes every account key from text.
func (ib *instabox) scrub(s string) string {
	for _, kv := range ib.environ {
		if k, v, ok := strings.Cut(kv, "="); ok && strings.HasPrefix(k, "INSTABOX_API_KEY") && len(v) > 4 {
			s = strings.ReplaceAll(s, v, "[key]")
		}
	}
	return s
}

func (ib *instabox) command(ctx context.Context, account int, args ...string) *exec.Cmd {
	full := append(append([]string{}, ib.cli[1:]...), args...)
	c := exec.CommandContext(ctx, ib.cli[0], full...) // #nosec G204 -- the developer's own CLI path and fixed subcommands
	c.Env = ib.childEnv(account)
	return c
}

// run runs a subcommand and returns its stdout; a failure carries stderr.
func (ib *instabox) run(ctx context.Context, account int, args ...string) (string, error) {
	var stdout, stderr bytes.Buffer
	c := ib.command(ctx, account, args...)
	c.Stdout, c.Stderr = &stdout, &stderr
	if err := c.Run(); err != nil {
		return stdout.String(), fmt.Errorf("instabox %s (account %d): %w: %s", args[0], account, err, ib.scrub(strings.TrimSpace(stderr.String()+stdout.String())))
	}
	return stdout.String(), nil
}

type lsBox struct {
	Name          string     `json:"name"`
	State         string     `json:"state"`
	CooldownUntil *time.Time `json:"cooldownUntil"`
}

func parseList(b []byte) ([]lsBox, error) {
	var boxes []lsBox
	if err := json.Unmarshal(b, &boxes); err != nil {
		return nil, fmt.Errorf("instabox ls: not JSON: %w", err)
	}
	return boxes, nil
}

// Inspect implements Cloud.
func (ib *instabox) Inspect(ctx context.Context, account int) (AcctInfo, error) {
	if ib.key(account) == "" {
		return AcctInfo{}, fmt.Errorf("account %d has no key in %s", account, keyEnv(account))
	}
	out, err := ib.run(ctx, account, "ls", "--json")
	if err != nil {
		return AcctInfo{}, err
	}
	boxes, err := parseList(([]byte)(out))
	if err != nil {
		return AcctInfo{}, err
	}
	info := AcctInfo{Reachable: true}
	for _, b := range boxes {
		if info.Box == nil || b.State == stateRunning {
			bi := BoxInfo{Name: b.Name, State: b.State}
			if b.CooldownUntil != nil {
				bi.CooldownUntil = *b.CooldownUntil
			}
			info.Box = &bi
		}
	}
	return info, nil
}

// Create implements Cloud.
func (ib *instabox) Create(ctx context.Context, account int, name string) error {
	_, err := ib.run(ctx, account, "create", "--name", name, "--template", "agent-browser", "--json")
	return err
}

// Resume implements Cloud: resume a paused box, start a stopped one.
func (ib *instabox) Resume(ctx context.Context, account int, name string) error {
	info, err := ib.Inspect(ctx, account)
	if err != nil {
		return err
	}
	verb := "resume"
	if info.Box != nil && info.Box.State == stateStopped {
		verb = "start"
	}
	_, err = ib.run(ctx, account, verb, name, "--json")
	return err
}

// Stop implements Cloud.
func (ib *instabox) Stop(ctx context.Context, account int, name string) error {
	_, err := ib.run(ctx, account, "stop", name, "--json")
	return err
}

// box is a Machine on an InstaBox box.
type box struct {
	ib      *instabox
	account int
	name    string
}

// Dir implements Machine.
func (b box) Dir() string { return remoteDir }

// shellQuote quotes one word for bash.
func shellQuote(s string) string {
	if s != "" && strings.Trim(s, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789@%+=:,./-_") == "" {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

type execResult struct {
	Stdout   string `json:"stdout"`
	Stderr   string `json:"stderr"`
	ExitCode int    `json:"exitCode"`
	TimedOut bool   `json:"timedOut"`
}

// Run implements Machine.
func (b box) Run(ctx context.Context, c Cmd) (string, error) {
	timeout := int(c.Timeout.Seconds())
	if timeout <= 0 || timeout > 600 {
		timeout = 600
	}
	args := []string{"exec", b.name, "--json", "--cwd", remoteDir, "--timeout", strconv.Itoa(timeout)}
	for _, e := range c.Env {
		args = append(args, "--env", e)
	}
	words := make([]string, len(c.Args))
	for i, w := range c.Args {
		words[i] = shellQuote(w)
	}
	args = append(args, "--", strings.Join(words, " "))
	out, err := b.ib.run(ctx, b.account, args...)
	var res execResult
	if jerr := json.Unmarshal([]byte(out), &res); jerr != nil {
		return out, errors.Join(err, jerr)
	}
	text := res.Stdout + res.Stderr
	switch {
	case res.TimedOut:
		return text, fmt.Errorf("timed out after %ds", timeout)
	case res.ExitCode != 0:
		return text, fmt.Errorf("exit status %d", res.ExitCode)
	}
	return text, nil
}

// Sync implements Machine: copy each path from the repo into remoteDir.
func (b box) Sync(ctx context.Context, root string, paths []string) error {
	for _, p := range paths {
		local := filepath.Join(root, filepath.FromSlash(p))
		fi, err := os.Stat(local)
		if err != nil {
			return err
		}
		dst := b.name + ":" + path.Join(remoteDir, p)
		args := []string{"cp", "-p", local, dst}
		if fi.IsDir() {
			args = []string{"cp", "-r", "-p", local + string(filepath.Separator) + ".", dst}
		}
		if _, err := b.ib.run(ctx, b.account, args...); err != nil {
			return err
		}
	}
	return nil
}
