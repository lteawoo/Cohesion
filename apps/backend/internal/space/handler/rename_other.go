//go:build !darwin && !linux && !windows

package handler

import "errors"

func renameNoReplace(source, destination string) error {
	return errors.ErrUnsupported
}
