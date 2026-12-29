package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Navaladi2019/TicketingSystem/internal/secret"
	"github.com/Navaladi2019/TicketingSystem/internal/secret/open"
)

type env map[string]string

func (e env) lookup(key string) (string, bool) { v, ok := e[key]; return v, ok }

// cli runs one command as main does and returns its exit code and log lines.
func cli(t *testing.T, e env, args ...string) (int, []map[string]any) {
	t.Helper()
	var out bytes.Buffer
	code := run(t.Context(), args, e.lookup, &out)
	return code, logLines(t, out.String())
}

func logLines(t *testing.T, out string) []map[string]any {
	t.Helper()
	var lines []map[string]any
	for line := range strings.Lines(out) {
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("not a JSON line: %s", line)
		}
		lines = append(lines, m)
	}
	return lines
}

// keyFiles is one key pair in files, as keygen writes them.
type keyFiles struct {
	pair            secret.Pair
	public, private string
	id              string
}

func newKeyFiles(t *testing.T, pair secret.Pair) keyFiles {
	t.Helper()
	dir := t.TempDir()
	k := keyFiles{pair: pair, public: filepath.Join(dir, "public.pem"), private: filepath.Join(dir, "private.pem")}
	code, lines := cli(t, env{"NAVA_ENV": "dev"}, "keygen", "--pair", string(pair), "--public-out", k.public, "--private-out", k.private)
	if code != exitDone || len(lines) != 1 {
		t.Fatalf("keygen: exit %d, %v", code, lines)
	}
	k.id, _ = lines[0]["kek_id"].(string)
	return k
}

func TestKeygen(t *testing.T) {
	dir := t.TempDir()
	public, private := filepath.Join(dir, "pub"), filepath.Join(dir, "prv")
	args := []string{"keygen", "--pair", "outbound", "--public-out", public, "--private-out", private}
	code, lines := cli(t, env{}, append(args, "--holder", "Ana", "--holder", "Ben")...)
	if code != exitDone || len(lines) != 1 {
		t.Fatalf("exit %d, %v", code, lines)
	}
	k, err := secret.ReadPublicFile(public, secret.PairOutbound)
	if err != nil {
		t.Fatal(err)
	}
	o, err := open.ReadPrivateFile(private, secret.PairOutbound)
	if err != nil {
		t.Fatal(err)
	}
	if lines[0]["kek_id"] != k.KEKID() || !slices.Equal(o.KEKIDs(), []string{k.KEKID()}) {
		t.Errorf("logged %v, public file %s, private file %v", lines[0]["kek_id"], k.KEKID(), o.KEKIDs())
	}
	if h, _ := lines[0]["holders"].([]any); len(h) != 2 || h[0] != "Ana" || h[1] != "Ben" {
		t.Errorf("holders = %v", lines[0]["holders"])
	}
	if runtime.GOOS != "windows" {
		fi, err := os.Stat(private)
		if err != nil {
			t.Fatal(err)
		}
		if fi.Mode().Perm() != 0o600 {
			t.Errorf("private file mode = %o, want 600", fi.Mode().Perm())
		}
	}
	if fi, err := os.Stat(private); err != nil || fi.Size() == 0 {
		t.Errorf("private file: %v, %v", fi, err)
	}
}

func TestKeygenNeedsTwoHolders(t *testing.T) {
	for name, tc := range map[string]struct {
		env     env
		holders []string
		want    int
	}{
		"none":                  {env{}, nil, exitRefused},
		"one":                   {env{}, []string{"Ana"}, exitRefused},
		"the same twice":        {env{}, []string{"Ana", "Ana"}, exitRefused},
		"the same but for case": {env{}, []string{"Ana", " ana "}, exitRefused},
		"one is empty":          {env{}, []string{"Ana", " "}, exitRefused},
		"production":            {env{"NAVA_ENV": "production"}, []string{"Ana"}, exitRefused},
		"two":                   {env{}, []string{"Ana", "Ben"}, exitDone},
		"none in dev":           {env{"NAVA_ENV": "dev"}, nil, exitDone},
	} {
		dir := t.TempDir()
		args := []string{"keygen", "--pair", "inbound", "--public-out", filepath.Join(dir, "pub"), "--private-out", filepath.Join(dir, "prv")}
		for _, h := range tc.holders {
			args = append(args, "--holder", h)
		}
		if code, lines := cli(t, tc.env, args...); code != tc.want {
			t.Errorf("%s: exit %d, want %d: %v", name, code, tc.want, lines)
		}
		files, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		if wrote := len(files) > 0; wrote != (tc.want == exitDone) {
			t.Errorf("%s: wrote %d files", name, len(files))
		}
	}
}

func TestKeygenNeverOverwrites(t *testing.T) {
	for _, existing := range []string{"pub", "prv"} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, existing), []byte("precious"), 0o600); err != nil {
			t.Fatal(err)
		}
		code, _ := cli(t, env{"NAVA_ENV": "dev"}, "keygen", "--pair", "inbound",
			"--public-out", filepath.Join(dir, "pub"), "--private-out", filepath.Join(dir, "prv"))
		if code != exitRefused {
			t.Errorf("%s exists: exit %d, want %d", existing, code, exitRefused)
		}
		files, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(filepath.Join(dir, existing))
		if err != nil || string(got) != "precious" || len(files) != 1 {
			t.Errorf("%s exists: it holds %q, %d files, %v", existing, got, len(files), err)
		}
	}
	// A file that can't be written isn't refused input.
	if code, _ := cli(t, env{"NAVA_ENV": "dev"}, "keygen", "--pair", "inbound", "--public-out", "x",
		"--private-out", filepath.Join(t.TempDir(), "missing", "prv")); code != exitError {
		t.Errorf("missing directory: exit %d, want %d", code, exitError)
	}
}

// Refused input: exit 2 before the database is used. The URL here leads
// nowhere, so using it would give exit 1.
func TestRefusedInput(t *testing.T) {
	const deadURL = "postgres://nava_rekey:hunter2@127.0.0.1:1/nava"
	in, in2, out := newKeyFiles(t, secret.PairInbound), newKeyFiles(t, secret.PairInbound), newKeyFiles(t, secret.PairOutbound)
	full := env{"NAVA_SECRETS_DATABASE_URL": deadURL, "NAVA_SECRETS_PRIVATE_FILE": in.private}
	without := func(key string) env {
		e := env{}
		for k, v := range full {
			if k != key {
				e[k] = v
			}
		}
		return e
	}
	for name, tc := range map[string]struct {
		env  env
		args []string
	}{
		"no command":                {full, nil},
		"unknown command":           {full, []string{"open"}},
		"unknown flag":              {full, []string{"status", "--x"}},
		"extra argument":            {full, []string{"status", "--expect", in.id, "x"}},
		"keygen, no pair":           {full, []string{"keygen", "--public-out", "x", "--private-out", "y"}},
		"keygen, no files":          {full, []string{"keygen", "--pair", "inbound", "--holder", "a", "--holder", "b"}},
		"keygen, unknown flag":      {full, []string{"keygen", "--x"}},
		"rekey, unknown flag":       {full, []string{"rekey", "--x"}},
		"rekey, unknown pair":       {full, []string{"rekey", "--pair", "both", "--to", in2.public, "--expect", in2.id}},
		"rekey, another id":         {full, []string{"rekey", "--pair", "inbound", "--to", in2.public, "--expect", in.id}},
		"rekey, no expected id":     {full, []string{"rekey", "--pair", "inbound", "--to", in2.public}},
		"rekey, no file":            {full, []string{"rekey", "--pair", "inbound", "--to", "missing", "--expect", in2.id}},
		"rekey, private as public":  {full, []string{"rekey", "--pair", "inbound", "--to", in2.private, "--expect", in2.id}},
		"rekey, other pair's file":  {full, []string{"rekey", "--pair", "inbound", "--to", out.public, "--expect", in2.id}},
		"rekey, other pair's id":    {full, []string{"rekey", "--pair", "inbound", "--to", out.public, "--expect", out.id}},
		"rekey, no private file":    {without("NAVA_SECRETS_PRIVATE_FILE"), []string{"rekey", "--pair", "inbound", "--to", in2.public, "--expect", in2.id}},
		"rekey, wrong private file": {full, []string{"rekey", "--pair", "outbound", "--to", out.public, "--expect", out.id}},
		"rekey, no database":        {without("NAVA_SECRETS_DATABASE_URL"), []string{"rekey", "--pair", "inbound", "--to", in2.public, "--expect", in2.id}},
		"drop, unknown flag":        {full, []string{"drop", "--x"}},
		"drop, no pair":             {full, []string{"drop", "--old", in.id, "--target", in2.id}},
		"drop, old = target":        {full, []string{"drop", "--pair", "inbound", "--old", in.id, "--target", in.id}},
		"drop, two pairs":           {full, []string{"drop", "--pair", "inbound", "--old", in.id, "--target", out.id}},
		"drop, not a KEK id":        {full, []string{"drop", "--pair", "inbound", "--old", "inbound", "--target", in.id}},
		"drop, no database":         {without("NAVA_SECRETS_DATABASE_URL"), []string{"drop", "--pair", "inbound", "--old", in.id, "--target", in2.id}},
		"status, nothing expected":  {full, []string{"status"}},
		"status, not a KEK id":      {full, []string{"status", "--expect", "x"}},
		"status, two of a pair":     {full, []string{"status", "--expect", in.id, "--expect", in2.id}},
		"status, bad URL":           {env{"NAVA_SECRETS_DATABASE_URL": "postgres://u:hunter2@h:port/db"}, []string{"status", "--expect", in.id}},
	} {
		code, lines := cli(t, tc.env, tc.args...)
		if code != exitRefused || len(lines) != 1 || lines[0]["level"] != "ERROR" {
			t.Errorf("%s: exit %d, %v; want %d and one error line", name, code, lines, exitRefused)
		}
		for _, l := range lines {
			if text, _ := l["error"].(string); strings.Contains(text, "hunter2") {
				t.Errorf("%s: the password is in the log: %s", name, text)
			}
		}
	}
	code, lines := cli(t, full, "status", "--expect", in.id)
	if code != exitError || len(lines) != 1 || strings.Contains(lines[0]["error"].(string), "hunter2") {
		t.Errorf("no server: exit %d, %v; want %d without the password", code, lines, exitError)
	}
}

// D12: the keepalive settings are the dialer's, and none is sent to the server.
func TestConnectionSettings(t *testing.T) {
	d := dialer()
	if k := d.KeepAliveConfig; !k.Enable || k.Idle != 10*time.Second || k.Interval != 5*time.Second || k.Count != 3 {
		t.Errorf("keepalive = %+v", k)
	}
	used := errors.New("the dialer is used")
	d.Control = func(string, string, syscall.RawConn) error { return used }
	cfg, err := poolConfig("postgres://u:p@h/db", d)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cfg.ConnConfig.DialFunc(t.Context(), "tcp", "127.0.0.1:1"); !errors.Is(err, used) {
		t.Errorf("the pool connects without the dialer: %v", err)
	}
	for name := range cfg.ConnConfig.RuntimeParams {
		if strings.HasPrefix(name, "keepalives") || strings.HasSuffix(name, "_timeout") {
			t.Errorf("sent to the server for the whole session: %s", name)
		}
	}
}
