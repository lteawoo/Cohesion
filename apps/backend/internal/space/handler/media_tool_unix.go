//go:build !windows

package handler

import "os/exec"

func resolveMediaTool(name string) (string, error) {
	return exec.LookPath(name)
}
