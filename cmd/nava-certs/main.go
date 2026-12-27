// Command nava-certs creates certificate authorities, keys, signing requests
// and certificates for our servers and for Temporal (ADR-027 D2, D3). It reads
// arguments; internal/certs does the work.
//
// Exit codes: 0 done, 1 refused or failed, 2 wrong usage.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/Navaladi2019/TicketingSystem/internal/certs"
)

const (
	exitOK     = 0
	exitFailed = 1
	exitUsage  = 2
)

const usage = `nava-certs issues certificates from our own offline authorities.

Usage:
  nava-certs ca new --kind server|temporal-client|temporal-internode --env E --pod P
                    --holder A --holder B --out DIR --passphrase-file FILE
  nava-certs request --name N --out DIR
  nava-certs sign --ca DIR --csr FILE --out FILE --by NAME --confirm NAME
                    --passphrase-file FILE
  nava-certs show FILE
  nava-certs dev --out DIR [--force]

--passphrase-file - reads the passphrase from standard input. One final line
break is dropped. It needs at least 16 characters.
Run request on the server that will use the key; run ca new and sign offline.
`

// errUsage marks a command line that can't be understood.
var errUsage = errors.New("wrong usage")

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

// run executes one command line and returns its exit code.
func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	err := dispatch(args, stdin, stdout)
	switch {
	case err == nil:
		return exitOK
	case errors.Is(err, flag.ErrHelp):
		fmt.Fprint(stdout, usage)
		return exitOK
	case errors.Is(err, errUsage):
		fmt.Fprintf(stderr, "nava-certs: %v\n\n%s", err, usage)
		return exitUsage
	default:
		fmt.Fprintf(stderr, "nava-certs: %v\n", err)
		return exitFailed
	}
}

func dispatch(args []string, stdin io.Reader, stdout io.Writer) error {
	issuer := certs.NewIssuer(stdout)
	command := ""
	if len(args) > 0 {
		command, args = args[0], args[1:]
	}
	switch command {
	case "ca":
		if len(args) == 0 || args[0] != "new" {
			return fmt.Errorf("%w: the only ca command is ca new", errUsage)
		}
		return caNew(issuer, args[1:], stdin)
	case "request":
		return request(issuer, args)
	case "sign":
		return sign(issuer, args, stdin)
	case "show":
		return show(issuer, args)
	case "dev":
		return dev(issuer, args)
	case "help", "-h", "-help", "--help":
		return flag.ErrHelp
	default:
		return fmt.Errorf("%w: unknown or missing command", errUsage)
	}
}

func caNew(issuer *certs.Issuer, args []string, stdin io.Reader) error {
	var r certs.CARequest
	var kind, passphraseFile string
	fs := newFlags("ca new")
	fs.StringVar(&kind, "kind", "", "")
	fs.StringVar(&r.Environment, "env", "", "")
	fs.StringVar(&r.Pod, "pod", "", "")
	fs.StringVar(&r.Dir, "out", "", "")
	fs.StringVar(&passphraseFile, "passphrase-file", "", "")
	fs.Func("holder", "", func(name string) error {
		r.Holders = append(r.Holders, name)
		return nil
	})
	if err := parse(fs, args, 0, "kind", "env", "pod", "out", "passphrase-file"); err != nil {
		return err
	}
	r.Kind = certs.Kind(kind)
	var err error
	if r.Passphrase, err = readPassphrase(passphraseFile, stdin); err != nil {
		return err
	}
	return issuer.NewCA(r)
}

func request(issuer *certs.Issuer, args []string) error {
	fs := newFlags("request")
	name := fs.String("name", "", "")
	out := fs.String("out", "", "")
	if err := parse(fs, args, 0, "name", "out"); err != nil {
		return err
	}
	return issuer.Request(*name, *out)
}

func sign(issuer *certs.Issuer, args []string, stdin io.Reader) error {
	var r certs.SignRequest
	var passphraseFile string
	fs := newFlags("sign")
	fs.StringVar(&r.CADir, "ca", "", "")
	fs.StringVar(&r.CSRFile, "csr", "", "")
	fs.StringVar(&r.OutFile, "out", "", "")
	fs.StringVar(&r.By, "by", "", "")
	fs.StringVar(&r.Confirm, "confirm", "", "")
	fs.StringVar(&passphraseFile, "passphrase-file", "", "")
	if err := parse(fs, args, 0, "ca", "csr", "out", "by", "confirm", "passphrase-file"); err != nil {
		return err
	}
	var err error
	if r.Passphrase, err = readPassphrase(passphraseFile, stdin); err != nil {
		return err
	}
	return issuer.Sign(r)
}

func show(issuer *certs.Issuer, args []string) error {
	fs := newFlags("show")
	if err := parse(fs, args, 1); err != nil {
		return err
	}
	return issuer.Show(fs.Arg(0))
}

func dev(issuer *certs.Issuer, args []string) error {
	fs := newFlags("dev")
	out := fs.String("out", "", "")
	force := fs.Bool("force", false, "")
	if err := parse(fs, args, 0, "out"); err != nil {
		return err
	}
	return issuer.Dev(*out, *force)
}

func newFlags(name string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(io.Discard) // run prints the error and the usage once
	return fs
}

// parse reads the flags and checks that the required ones have a value. It
// never repeats what was typed, nor the flag package's error, which does:
// someone may have typed the passphrase there.
func parse(fs *flag.FlagSet, args []string, positional int, required ...string) error {
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return err
		}
		return fmt.Errorf("%w: %s has an unknown flag, or a flag without a valid value", errUsage, fs.Name())
	}
	if fs.NArg() != positional {
		return fmt.Errorf("%w: %s takes %d arguments besides its flags, not %d", errUsage, fs.Name(), positional, fs.NArg())
	}
	for _, name := range required {
		if fs.Lookup(name).Value.String() == "" {
			return fmt.Errorf("%w: %s needs --%s", errUsage, fs.Name(), name)
		}
	}
	return nil
}

// readPassphrase reads a file, or standard input for "-", and drops one final
// line break. Its error leaves out the path: someone may have typed the
// passphrase itself there.
func readPassphrase(path string, stdin io.Reader) (string, error) {
	var b []byte
	var err error
	if path == "-" {
		b, err = io.ReadAll(stdin)
	} else {
		b, err = os.ReadFile(path) //nolint:gosec // G304: the operator names the passphrase file
	}
	if err != nil {
		var pathErr *os.PathError
		if errors.As(err, &pathErr) {
			err = pathErr.Err
		}
		return "", fmt.Errorf("read passphrase: %w", err)
	}
	text, ended := strings.CutSuffix(string(b), "\n")
	if ended {
		text = strings.TrimSuffix(text, "\r")
	}
	return text, nil
}
