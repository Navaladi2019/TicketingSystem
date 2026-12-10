package operatorcli

import (
	"errors"
	"io"
	"os"
	"strings"
)

// readLineRaw reads bytes up to a newline, one at a time, so nothing past the
// line is consumed from the terminal.
func readLineRaw(r io.Reader) (string, error) {
	var sb strings.Builder
	b := make([]byte, 1)
	for {
		n, err := r.Read(b)
		if n == 1 {
			if b[0] == '\n' {
				break
			}
			sb.WriteByte(b[0])
		}
		if err != nil {
			if errors.Is(err, io.EOF) && sb.Len() > 0 {
				break
			}
			return "", err
		}
	}
	return strings.TrimRight(sb.String(), "\r"), nil
}

// osTerminal is the real terminal: standard input.
type osTerminal struct{}

func (osTerminal) Interactive() bool { return isTerminal(os.Stdin) }
func (osTerminal) ReadSecret() (string, error) {
	return readNoEcho(os.Stdin)
}
