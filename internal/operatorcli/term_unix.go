//go:build linux || darwin || freebsd || netbsd || openbsd

package operatorcli

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

// isTerminal reports whether f is a terminal.
func isTerminal(f *os.File) bool {
	_, err := unix.IoctlGetTermios(int(f.Fd()), ioctlGet)
	return err == nil
}

// readNoEcho reads one line from the terminal with echo turned off.
func readNoEcho(f *os.File) (string, error) {
	fd := int(f.Fd())
	old, err := unix.IoctlGetTermios(fd, ioctlGet)
	if err != nil {
		return "", errors.New("standard input is not a terminal")
	}
	noEcho := *old
	noEcho.Lflag &^= unix.ECHO
	if err := unix.IoctlSetTermios(fd, ioctlSet, &noEcho); err != nil {
		return "", errors.New("cannot turn off echo on the terminal")
	}
	defer func() { _ = unix.IoctlSetTermios(fd, ioctlSet, old) }()
	return readLineRaw(f)
}
