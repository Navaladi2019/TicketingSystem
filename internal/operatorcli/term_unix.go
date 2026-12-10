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

// noEcho turns echo off on the terminal and returns the call that turns it back on.
func noEcho(f *os.File) (func(), error) {
	fd := int(f.Fd())
	old, err := unix.IoctlGetTermios(fd, ioctlGet)
	if err != nil {
		return nil, errors.New("standard input is not a terminal")
	}
	quiet := *old
	quiet.Lflag &^= unix.ECHO
	if err := unix.IoctlSetTermios(fd, ioctlSet, &quiet); err != nil {
		return nil, errors.New("cannot turn off echo on the terminal")
	}
	return func() { _ = unix.IoctlSetTermios(fd, ioctlSet, old) }, nil
}
