//go:build !linux && !darwin && !windows

package fsops

import "errors"

func renameEntry(uintptr, string, uintptr, string, bool) error { return errors.ErrUnsupported }
