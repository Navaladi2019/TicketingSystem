//go:build darwin || freebsd || netbsd || openbsd

package operatorcli

import "golang.org/x/sys/unix"

const (
	ioctlGet = unix.TIOCGETA
	ioctlSet = unix.TIOCSETA
)
