//go:build !darwin && !linux && !windows

package fsops

import "errors"

func makePrivateStagingDir(uintptr, string) error { return errors.ErrUnsupported }

func restoreCollectionInheritance(uintptr, string, uintptr, string) error {
	return errors.ErrUnsupported
}
