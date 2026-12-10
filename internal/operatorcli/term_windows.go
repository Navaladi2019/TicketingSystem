//go:build windows

package operatorcli

import (
	"errors"
	"os"

	"golang.org/x/sys/windows"
)

// isTerminal reports whether f is a console.
func isTerminal(f *os.File) bool {
	var mode uint32
	return windows.GetConsoleMode(windows.Handle(f.Fd()), &mode) == nil
}

// noEcho turns echo off on the console and returns the call that turns it back on.
func noEcho(f *os.File) (func(), error) {
	h := windows.Handle(f.Fd())
	var old uint32
	if err := windows.GetConsoleMode(h, &old); err != nil {
		return nil, errors.New("standard input is not a terminal")
	}
	if err := windows.SetConsoleMode(h, old&^windows.ENABLE_ECHO_INPUT); err != nil {
		return nil, errors.New("cannot turn off echo on the terminal")
	}
	return func() { _ = windows.SetConsoleMode(h, old) }, nil
}
