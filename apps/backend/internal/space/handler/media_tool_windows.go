package handler

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
	"taeu.kr/cohesion/internal/config"
)

func resolveMediaTool(name string) (string, error) {
	var tools string
	if dir := config.ConfigDir(); filepath.IsAbs(dir) {
		tools = filepath.Join(dir, "media-tools")
	}
	if tools != "" {
		if dir := activeBundle(tools); dir != "" {
			if path, err := findWindowsMediaTool(name, dir, "", ""); err == nil {
				return path, nil
			}
		}
	}
	cwd, err := os.Getwd()
	if err != nil {
		return "", err
	}
	return findWindowsMediaTool(name, tools, os.Getenv("PATH"), cwd)
}

// Check only exact executable names. A service's current directory, relative
// PATH entries and PATHEXT shell scripts are not installation locations.
func findWindowsMediaTool(name, installDir, searchPath, cwd string) (string, error) {
	switch name {
	case "ffmpeg", "ffprobe":
	default:
		return "", exec.ErrNotFound
	}
	for i, dir := range append([]string{installDir}, filepath.SplitList(searchPath)...) {
		if !filepath.IsAbs(dir) {
			continue
		}
		if i > 0 && (strings.EqualFold(filepath.Clean(dir), filepath.Clean(cwd)) || strings.EqualFold(filepath.Clean(dir), filepath.Clean(installDir))) {
			continue
		}
		path := filepath.Join(dir, name+".exe")
		if i == 0 && !plainInstallPath(path) {
			continue
		}
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
			return path, nil
		}
	}
	return "", fmt.Errorf("%s.exe not found in config/media-tools or on the service PATH: %w", name, exec.ErrNotFound)
}

// Check every component because opening the executable follows directory junctions.
func plainInstallPath(path string) bool {
	for {
		ptr, err := windows.UTF16PtrFromString(path)
		if err != nil {
			return false
		}
		attrs, err := windows.GetFileAttributes(ptr)
		if err != nil || attrs&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
			return false
		}
		parent := filepath.Dir(path)
		if parent == path {
			return true
		}
		path = parent
	}
}
