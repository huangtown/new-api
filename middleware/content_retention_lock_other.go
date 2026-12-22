//go:build !windows && !darwin && !dragonfly && !freebsd && !linux && !netbsd && !openbsd

package middleware

import (
	"errors"
	"os"
)

func lockContentRetentionArchive(_ *os.File) error {
	return errors.New("content retention file locking is unavailable on this operating system")
}
