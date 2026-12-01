//go:build !linux && !darwin && !windows

package fsops

import "errors"

func renameNoReplace(uintptr, string, uintptr, string) error { return errors.ErrUnsupported }
