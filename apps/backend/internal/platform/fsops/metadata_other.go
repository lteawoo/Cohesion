//go:build !linux && !darwin && !windows

package fsops

import "errors"

func checkStagingParent(uintptr) error { return errors.ErrUnsupported }

func preserveFileMetadata(uintptr, string, uintptr, string, bool) error { return errors.ErrUnsupported }
