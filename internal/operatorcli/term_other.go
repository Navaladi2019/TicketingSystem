//go:build !windows && !linux && !darwin && !freebsd && !netbsd && !openbsd

package operatorcli

import (
	"errors"
	"os"
)

func isTerminal(*os.File) bool { return false }

func noEcho(*os.File) (func(), error) {
	return nil, errors.New("hidden input is not supported on this platform; use the environment")
}
