//go:build !windows

package system

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

func lockStatusFile(f *os.File) error {
	for {
		err := unix.Flock(int(f.Fd()), unix.LOCK_EX)
		if !errors.Is(err, unix.EINTR) {
			return err
		}
	}
}

func readStatusFile(path string) ([]byte, error) { return os.ReadFile(path) }
