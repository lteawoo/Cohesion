package handler

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"

	"taeu.kr/cohesion/internal/libraryindex"
)

// Older FFmpeg has a non-seekable pipe protocol. Its cache wrapper makes tail-moov
// MP4s seekable at the cost of temporary disk usage. Larger inputs use streaming.
const thumbnailCacheLimit = 256 << 20

type posterTool struct {
	path            string
	info            os.FileInfo
	fd, pipe, cache bool
}

var posterCapabilities struct {
	sync.Mutex
	tool posterTool
}

func thumbnailFFmpeg(ctx context.Context) (posterTool, error) {
	path, err := resolveMediaTool("ffmpeg")
	if err != nil {
		return posterTool{}, err
	}
	info, err := os.Stat(path)
	if err != nil {
		return posterTool{}, err
	}
	posterCapabilities.Lock()
	defer posterCapabilities.Unlock()
	t := posterCapabilities.tool
	if t.path == path && os.SameFile(t.info, info) && t.info.Size() == info.Size() && t.info.ModTime().Equal(info.ModTime()) {
		return t, nil
	}
	out := limitedOutput{limit: 64 << 10}
	cmd := exec.CommandContext(ctx, path, "-hide_banner", "-protocols")
	cmd.Stdout = &out
	cmd.Dir = filepath.Dir(path)
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return posterTool{}, ctx.Err()
		}
		return posterTool{}, errors.Join(libraryindex.FailureToolIncompatible, err)
	}
	t = posterTool{path: path, info: info}
	input, _, _ := strings.Cut(out.buf.String(), "Output:")
	for _, protocol := range strings.Fields(input) {
		switch protocol {
		case "fd":
			t.fd = true
		case "pipe":
			t.pipe = true
		case "cache":
			t.cache = true
		}
	}
	if !t.fd && !t.pipe {
		return posterTool{}, libraryindex.FailureToolIncompatible
	}
	posterCapabilities.tool = t
	return t, nil
}

func (t posterTool) input(size int64) string {
	if t.fd {
		return "fd:"
	}
	if t.cache && size <= thumbnailCacheLimit {
		return "cache:pipe:0"
	}
	return "pipe:0"
}

func (t posterTool) frame(ctx context.Context, f *os.File, size int64, input, offset string) ([]byte, error) {
	args := []string{"-v", "error", "-nostdin", "-threads", "1", "-filter_threads", "1", "-max_pixels", "40000000"}
	protocols := "pipe"
	var stdin io.Reader = f
	if input == "fd:" {
		protocols = "fd"
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			return nil, err
		}
	} else {
		// Pin the byte range too: concurrent appends cannot grow the cache.
		stdin = io.NewSectionReader(f, 0, size)
		if input == "cache:pipe:0" {
			protocols = "cache,pipe"
			args = append(args, "-read_ahead_limit", "-1")
		}
	}
	if input != "pipe:0" {
		args = append(args, "-ss", offset)
	}
	args = append(args, "-protocol_whitelist", protocols, "-format_whitelist", mediaFormats, "-i", input)
	if input == "pipe:0" {
		args = append(args, "-ss", offset)
	}
	args = append(args, "-map", "0:V:0", "-an", "-sn", "-dn", "-frames:v", "1",
		"-vf", "scale=w=256:h=256:force_original_aspect_ratio=decrease:force_divisible_by=2,setsar=1",
		"-c:v", "mjpeg", "-threads", "1", "-q:v", "4", "-f", "image2pipe", "pipe:1")
	cmd := exec.CommandContext(ctx, t.path, args...)
	cmd.Stdin = stdin
	cmd.Dir = filepath.Dir(t.path)
	if input == "cache:pipe:0" {
		dir, err := os.MkdirTemp("", "cohesion-thumbnail-*")
		if err != nil {
			return nil, err
		}
		defer os.RemoveAll(dir)
		cmd.Env = append(cmd.Environ(), "TMP="+dir, "TEMP="+dir, "TMPDIR="+dir)
	}
	out := limitedOutput{limit: 256 << 10}
	cmd.Stdout = &out
	// Use Run with bounded stderr. Never expose file metadata or raw tool errors to API clients.
	var diagnostic strings.Builder
	cmd.Stderr = diagnosticPrefix{&diagnostic}
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			return nil, err
		}
		return nil, classifyPosterError(diagnostic.String())
	}
	return out.buf.Bytes(), nil
}

type diagnosticPrefix struct{ buffer *strings.Builder }

func (d diagnosticPrefix) Write(p []byte) (int, error) {
	remain := 4096 - d.buffer.Len()
	if remain > 0 {
		d.buffer.Write(p[:min(len(p), remain)])
	}
	return len(p), nil
}

func classifyPosterError(message string) error {
	s := strings.ToLower(message)
	switch {
	case strings.Contains(s, "exceeds specified max pixel count"):
		return libraryindex.FailureTooLarge
	case strings.Contains(s, "protocol not found"), strings.Contains(s, "unrecognized option"),
		strings.Contains(s, "option not found"), strings.Contains(s, "unknown encoder"), strings.Contains(s, "no such filter"):
		return libraryindex.FailureToolIncompatible
	case strings.Contains(s, "matches no streams"), strings.Contains(s, "decoder") && strings.Contains(s, "not found"),
		strings.Contains(s, "not on whitelist"):
		return libraryindex.FailureUnsupported
	default:
		return libraryindex.FailureDecodeFailed
	}
}
