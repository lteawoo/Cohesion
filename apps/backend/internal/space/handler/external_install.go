package handler

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"taeu.kr/cohesion/internal/config"
	"taeu.kr/cohesion/internal/platform/atomicfile"
)

const bundleVersion = "8.0.1"
const bundlePrefix = "ffmpeg-" + bundleVersion + "-essentials_build"
const bundleURL = "https://github.com/GyanD/codexffmpeg/releases/download/" + bundleVersion + "/" + bundlePrefix + ".zip"
const bundleDigest = "e2aaeaa0fdbc397d4794828086424d4aaa2102cef1fb6874f6ffd29c0b88b673"

var bundleName = regexp.MustCompile(`^bundle-[0-9]+$`)

func activeBundle(root string) string {
	marker := filepath.Join(root, "active")
	if !plainInstallPath(marker) {
		return ""
	}
	data, err := os.ReadFile(marker)
	if err != nil || !bundleName.Match(data) {
		return ""
	}
	return filepath.Join(root, string(data))
}
func currentBundle(bins []toolBinary) bool {
	dir := activeBundle(filepath.Join(config.ConfigDir(), "media-tools"))
	if dir == "" {
		return false
	}
	for _, b := range bins {
		if filepath.Dir(b.Path) != dir || !strings.HasPrefix(b.Version, bundleVersion+"-") {
			return false
		}
	}
	return len(bins) == 2
}

func installFFmpeg(ctx context.Context, root string) error {
	if !filepath.IsAbs(root) || !plainInstallPath(filepath.Dir(root)) {
		return errors.New("unsafe configuration directory")
	}
	if err := os.Mkdir(root, 0700); err != nil && !os.IsExist(err) {
		return err
	}
	if !plainInstallPath(root) {
		return errors.New("unsafe tool directory")
	}
	archive, err := os.CreateTemp(root, ".download-*")
	if err != nil {
		return err
	}
	defer os.Remove(archive.Name())
	defer archive.Close()
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, bundleURL, nil)
	if err != nil {
		return err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("download returned %d", res.StatusCode)
	}
	return publishBundle(ctx, root, archive, res.Body, bundleDigest, versionAt)
}

func publishBundle(ctx context.Context, root string, archive *os.File, src io.Reader, digest string, probe func(context.Context, string, string) (string, error)) error {
	hash := sha256.New()
	const maxArchive = 128 << 20
	size, err := io.Copy(io.MultiWriter(archive, hash), io.LimitReader(src, maxArchive+1))
	if err != nil {
		return err
	}
	if size > maxArchive || fmt.Sprintf("%x", hash.Sum(nil)) != digest {
		return errors.New("invalid package checksum")
	}
	contents, err := zip.NewReader(archive, size)
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp(root, "bundle-")
	if err != nil {
		return err
	}
	published := false
	defer func() {
		if !published {
			os.RemoveAll(dir)
		}
	}()
	for _, name := range []string{"ffmpeg", "ffprobe"} {
		member := bundlePrefix + "/bin/" + name + ".exe"
		in, err := contents.Open(member)
		if err != nil {
			return err
		}
		path := filepath.Join(dir, name+".exe")
		out, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0700)
		if err != nil {
			in.Close()
			return err
		}
		const maxBinary = 256 << 20
		n, copyErr := io.Copy(out, io.LimitReader(in, maxBinary+1))
		in.Close()
		closeErr := out.Close()
		if err := errors.Join(copyErr, closeErr); err != nil {
			return err
		}
		if n > maxBinary {
			return fmt.Errorf("%s exceeds package size limit", name)
		}
		start := time.Now()
		version, err := probe(ctx, path, name)
		if err != nil {
			return fmt.Errorf("%s version check after %s: %w", name, time.Since(start), err)
		}
		if !strings.HasPrefix(version, bundleVersion+"-") {
			return fmt.Errorf("%s version mismatch, expected %s", name, bundleVersion)
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	marker := filepath.Join(root, "active")
	if _, err = os.Lstat(marker); !os.IsNotExist(err) && !plainInstallPath(marker) {
		return errors.New("unsafe tool pointer")
	}
	if err = atomicfile.Write(marker, []byte(filepath.Base(dir)), 0600); err != nil {
		return err
	}
	published = true
	return nil
}
