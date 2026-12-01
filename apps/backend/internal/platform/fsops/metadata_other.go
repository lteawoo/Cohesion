//go:build !linux && !darwin && !windows

package fsops

import "errors"

func preserveFileMetadata(uintptr, string, uintptr, string, bool) error { return errors.ErrUnsupported }
