//go:build !windows

package handler

import (
	"os/exec"
	"path/filepath"
)

func resolveMediaTool(name string) (string, error) {
	return exec.LookPath(name)
}

func plainInstallPath(path string) bool {
	target, err := filepath.EvalSymlinks(path)
	return err == nil && target == path
}
