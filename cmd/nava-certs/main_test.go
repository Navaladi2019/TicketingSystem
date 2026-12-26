package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const passphrase = "correct horse battery"

func runCLI(stdin string, args ...string) (code int, stdout, stderr string) {
	var out, errOut bytes.Buffer
	code = run(args, strings.NewReader(stdin), &out, &errOut)
	return code, out.String(), errOut.String()
}

func TestIssueACertificate(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	at := func(name string) string { return filepath.Join(dir, name) }
	const name = "pg.pod1.staging.internal"
	// The file ends in a Windows line break and standard input in none: both
	// are the same passphrase.
	if err := os.WriteFile(at("pass"), []byte(passphrase+"\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct {
		stdin string
		args  []string
	}{
		{"", []string{"ca", "new", "--kind", "server", "--env", "staging", "--pod", "pod1", "--holder", "Ann", "--holder", "Bo", "--out", at("ca"), "--passphrase-file", at("pass")}},
		{"", []string{"request", "--name", name, "--out", at("server")}},
		{passphrase, []string{"sign", "--ca", at("ca"), "--csr", at("server/" + name + ".csr"), "--out", at("pg.pem"), "--by", "Ann", "--confirm", name, "--passphrase-file", "-"}},
	} {
		if code, _, stderr := runCLI(step.stdin, step.args...); code != 0 || stderr != "" {
			t.Fatalf("%s: exit code %d: %s", step.args[0], code, stderr)
		}
	}
	code, stdout, _ := runCLI("", "show", at("pg.pem"))
	if code != 0 || !strings.Contains(stdout, name) {
		t.Errorf("show: exit code %d: %s", code, stdout)
	}
}

func TestDev(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	for _, step := range []struct {
		args []string
		code int
	}{
		{[]string{"dev", "--out", dir}, 0},
		{[]string{"dev", "--out", dir}, 1},
		{[]string{"dev", "--out", dir, "--force"}, 0},
	} {
		if code, _, stderr := runCLI("", step.args...); code != step.code {
			t.Errorf("%q: exit code %d, want %d: %s", step.args[2:], code, step.code, stderr)
		}
	}
}

func TestExitCodes(t *testing.T) {
	t.Parallel()
	out := filepath.Join(t.TempDir(), "out")
	ca := []string{"ca", "new", "--kind", "server", "--env", "dev", "--pod", "pod1", "--out", out}
	for _, tc := range []struct {
		test  string
		stdin string
		args  []string
		code  int
	}{
		{"no command", "", nil, 2},
		{"unknown command", "", []string{"renew"}, 2},
		{"ca without new", "", []string{"ca"}, 2},
		{"unknown flag", "", []string{"dev", "--out", out, "--fast"}, 2},
		{"missing flag", "", []string{"request", "--name", "nava-core"}, 2},
		{"sign without --by", "", []string{"sign", "--ca", out, "--csr", out, "--out", out, "--confirm", "x", "--passphrase-file", "-"}, 2},
		{"show without a file", "", []string{"show"}, 2},
		{"show with a missing file", "", []string{"show", out}, 1},
		{"no passphrase file named", passphrase, ca, 2},
		{"missing passphrase file", "", append(ca[:len(ca):len(ca)], "--passphrase-file", out), 1},
		{"15 characters and a line break", "123456789012345\n", append(ca[:len(ca):len(ca)], "--passphrase-file", "-"), 1},
		{"only one line break is dropped", "123456789012345\n\n", append(ca[:len(ca):len(ca)], "--passphrase-file", "-"), 0},
		{"unknown name", "", []string{"request", "--name", "example.com", "--out", out + "2"}, 1},
	} {
		t.Run(tc.test, func(t *testing.T) {
			code, stdout, stderr := runCLI(tc.stdin, tc.args...)
			if code != tc.code {
				t.Errorf("exit code %d, want %d: %s", code, tc.code, stderr)
			}
			if tc.code != 0 && (stdout != "" || stderr == "") {
				t.Errorf("the error isn't on standard error only: %q %q", stdout, stderr)
			}
		})
	}
	for _, args := range [][]string{{"help"}, {"--help"}, {"sign", "-h"}} {
		if code, stdout, _ := runCLI("", args...); code != 0 || !strings.Contains(stdout, "Usage:") {
			t.Errorf("%q: exit code %d: %s", args, code, stdout)
		}
	}
}

// Someone may type the passphrase as an argument by mistake.
func TestAStrayArgumentIsNotRepeated(t *testing.T) {
	t.Parallel()
	code, stdout, stderr := runCLI("", "dev", "--out", t.TempDir(), passphrase)
	if code != 2 || strings.Contains(stdout+stderr, passphrase) {
		t.Errorf("exit code %d: %s%s", code, stdout, stderr)
	}
}
