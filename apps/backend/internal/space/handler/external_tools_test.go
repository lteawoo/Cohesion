package handler

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"taeu.kr/cohesion/internal/account"
	"taeu.kr/cohesion/internal/auth"
)

func TestPublishCompleteToolPair(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	makePackage := func(names ...string) []byte {
		var b bytes.Buffer
		w := zip.NewWriter(&b)
		for _, name := range names {
			file, err := w.Create(bundlePrefix + "/bin/" + name + ".exe")
			if err != nil {
				t.Fatal(err)
			}
			fmt.Fprint(file, name)
		}
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		return b.Bytes()
	}
	publish := func(body []byte, sum string) error {
		archive, err := os.CreateTemp(t.TempDir(), "archive")
		if err != nil {
			t.Fatal(err)
		}
		defer archive.Close()
		return publishBundle(t.Context(), root, archive, bytes.NewReader(body), sum, func(ctx context.Context, path, name string) (string, error) {
			data, err := os.ReadFile(path)
			if err != nil || string(data) != name {
				return "", fmt.Errorf("unexpected binary")
			}
			return bundleVersion + "-essentials_build", nil
		})
	}
	both := makePackage("ffmpeg", "ffprobe")
	hash := func(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }
	if err := publish(both, hash(both)); err != nil {
		t.Fatal(err)
	}
	dir := activeBundle(root)
	if dir == "" {
		t.Fatal("bundle not active")
	}
	for _, failure := range []error{context.DeadlineExceeded, fmt.Errorf("invalid version output")} {
		archive, err := os.CreateTemp(t.TempDir(), "archive")
		if err != nil {
			t.Fatal(err)
		}
		err = publishBundle(t.Context(), root, archive, bytes.NewReader(both), hash(both),
			func(context.Context, string, string) (string, error) { return "", failure })
		archive.Close()
		if !errors.Is(err, failure) || activeBundle(root) != dir {
			t.Fatalf("expected %v and unchanged bundle, got %v", failure, err)
		}
	}
	partial := makePackage("ffmpeg")
	for _, test := range []struct {
		body []byte
		sum  string
	}{{both, "bad"}, {partial, hash(partial)}} {
		if err := publish(test.body, test.sum); err == nil || activeBundle(root) != dir {
			t.Fatal("failed installation changed the active pair", err)
		}
	}
}

func TestExternalToolsAdministrator(t *testing.T) {
	h := NewHandler(nil, nil, nil)
	mux := http.NewServeMux()
	h.RegisterRoutes(mux)
	for _, test := range []struct {
		method, path string
		role         account.Role
		status       int
	}{
		{"GET", "/api/external-tools", "", 401}, {"GET", "/api/external-tools", "user", 403}, {"POST", "/api/external-tools/ffmpeg/install", "user", 403},
		{"GET", "/api/external-tools/ffmpeg/install", "admin", 405}, {"POST", "/api/external-tools/ffmpeg/install", "admin", 409},
		{"GET", "/api/external-tools", "admin", 200}, {"POST", "/api/external-tools/ffmpeg/recheck", "admin", 200},
	} {
		r := httptest.NewRequest(test.method, test.path, nil)
		if test.role != "" {
			r = r.WithContext(auth.WithClaims(r.Context(), &auth.Claims{Role: test.role}))
		}
		out := httptest.NewRecorder()
		mux.ServeHTTP(out, r)
		if out.Code != test.status {
			t.Fatalf("%v: %d", test, out.Code)
		}
	}
}
