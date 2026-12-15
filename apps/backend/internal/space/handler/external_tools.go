package handler

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"taeu.kr/cohesion/internal/account"
	"taeu.kr/cohesion/internal/auth"
	"taeu.kr/cohesion/internal/config"
	"taeu.kr/cohesion/internal/platform/web"
)

type toolBinary struct {
	Name    string `json:"name"`
	Path    string `json:"path,omitempty"`
	Version string `json:"version,omitempty"`
}
type toolReport struct {
	ID           string          `json:"id"`
	Binaries     []toolBinary    `json:"binaries"`
	Capabilities map[string]bool `json:"capabilities"`
	CanInstall   bool            `json:"canInstall"`
	Channel      string          `json:"channel"`
	OS           string          `json:"os"`
}

func versionAt(ctx context.Context, path, name string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "-version")
	cmd.Dir = filepath.Dir(path)
	out := limitedOutput{limit: 64 << 10}
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", fmt.Errorf("version command failed: %w", err)
	}
	words := strings.Fields(out.buf.String())
	if len(words) < 3 || words[0] != name || words[1] != "version" {
		return "", errors.New("invalid version output")
	}
	return words[2], nil
}

func (h *Handler) toolReport(ctx context.Context) toolReport {
	report := toolReport{ID: "ffmpeg", Channel: h.installChannel, OS: runtime.GOOS}
	for _, name := range []string{"ffmpeg", "ffprobe"} {
		b := toolBinary{Name: name}
		if p, err := resolveMediaTool(name); err == nil {
			b.Path, _ = filepath.Abs(p)
			b.Version, _ = versionAt(ctx, b.Path, name)
		}
		report.Binaries = append(report.Binaries, b)
	}
	encoder, probe := report.Binaries[0], report.Binaries[1]
	capCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	_, posterErr := thumbnailFFmpeg(capCtx)
	var playback playbackService
	if encoder.Version != "" {
		playback.initialize()
	}
	report.Capabilities = map[string]bool{"thumbnail": encoder.Version != "" && posterErr == nil, "transcode": probe.Version != "" && playback.encoder != ""}
	report.CanInstall = h.supportsManagedTools() && !currentBundle(report.Binaries)
	return report
}

func (h *Handler) supportsManagedTools() bool {
	return runtime.GOOS == "windows" && runtime.GOARCH == "amd64" && h.installChannel == "direct"
}

var installation sync.Mutex

func (h *Handler) handleExternalTools(w http.ResponseWriter, r *http.Request) *web.Error {
	w.Header().Set("Cache-Control", "private, no-store")
	claims, ok := auth.ClaimsFromContext(r.Context())
	if !ok {
		return &web.Error{Code: 401, Message: "Unauthorized"}
	}
	if claims.Role != account.RoleAdmin {
		return &web.Error{Code: 403, Message: "Administrator access required"}
	}
	action := r.PathValue("action")
	method := http.MethodGet
	if action != "" {
		method = http.MethodPost
	}
	if r.Method != method {
		w.Header().Set("Allow", method)
		return &web.Error{Code: 405, Message: "Method not allowed"}
	}
	switch action {
	case "":
	case "install":
		if !h.supportsManagedTools() {
			return &web.Error{Code: 409, Message: "System-managed tools"}
		}
		if !installation.TryLock() {
			return &web.Error{Code: 409, Message: "Installation in progress"}
		}
		defer installation.Unlock()
		if !currentBundle(h.toolReport(r.Context()).Binaries) {
			if err := installFFmpeg(r.Context(), filepath.Join(config.ConfigDir(), "media-tools")); err != nil {
				return &web.Error{Code: 503, Message: "Tool installation failed", Err: err}
			}
		}
	case "recheck":
	default:
		return &web.Error{Code: 404, Message: "Unknown tool action"}
	}
	ctx := r.Context()
	if action == "install" {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()
	}
	report := h.toolReport(ctx)
	if action != "" {
		h.playback.toolGeneration.Add(1)
	}
	if action != "" && h.libraryIndex != nil {
		signature := ""
		if report.Capabilities["thumbnail"] {
			signature = ThumbnailToolSignature()
		}
		if err := h.libraryIndex.RefreshThumbnailTools(ctx, signature); err != nil {
			return &web.Error{Code: 503, Message: "Could not refresh thumbnail jobs", Err: err}
		}
	}
	return writeJSON(w, 200, []toolReport{report})
}

func (h *Handler) SetToolInstallChannel(channel string) { h.installChannel = channel }
