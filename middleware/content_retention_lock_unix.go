//go:build darwin || dragonfly || freebsd || linux || netbsd || openbsd

package middleware

import (
	"os"

	"golang.org/x/sys/unix"
)

func lockContentRetentionArchive(file *os.File) error {
	return unix.Flock(int(file.Fd()), unix.LOCK_EX|unix.LOCK_NB)
}
