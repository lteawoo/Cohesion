package handler

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
)

// ThumbnailToolSignature identifies the encoder used by the background worker
// so a new installation can retry thumbnails that previously failed.
func ThumbnailToolSignature() string {
	path, err := resolveMediaTool("ffmpeg")
	if err != nil {
		return ""
	}
	path, err = filepath.Abs(path)
	if err != nil {
		return ""
	}
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%s\x00%d/%d", path, info.Size(), info.ModTime().UnixNano()))))
}
