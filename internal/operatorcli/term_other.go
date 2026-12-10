//go:build !windows && !linux && !darwin && !freebsd && !netbsd && !openbsd

package operatorcli

import (
	"errors"
	"os"
)

func isTerminal(*os.File) bool { return false }

func readNoEcho(*os.File) (string, error) {
	return "", errors.New("hidden input is not supported on this platform; use the environment")
}
