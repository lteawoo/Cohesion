//go:build !windows

package system

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

func lockStatusFile(f *os.File, exclusive bool) error {
	mode := unix.LOCK_SH
	if exclusive {
		mode = unix.LOCK_EX
	}
	for {
		err := unix.Flock(int(f.Fd()), mode)
		if !errors.Is(err, unix.EINTR) {
			return err
		}
	}
}

func readStatusFile(path string) ([]byte, error) { return os.ReadFile(path) }
