package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"taeu.kr/cohesion/internal/account"
	"taeu.kr/cohesion/internal/auth"
	"taeu.kr/cohesion/internal/platform/web"
	"taeu.kr/cohesion/internal/space"
)

type allowAllSpaceAccessService struct{}

func (s *allowAllSpaceAccessService) CanAccessSpaceByID(_ context.Context, _ string, _ int64, _ account.Permission) (bool, error) {
	return true, nil
}

type transferResponsePayload struct {
	Succeeded []string `json:"succeeded"`
	Skipped   []string `json:"skipped"`
	Failed    []struct {
		Path   string `json:"path"`
		Reason string `json:"reason"`
		Code   string `json:"code"`
	} `json:"failed"`
}

func newTransferRequest(
	t *testing.T,
	op string,
	conflictPolicy string,
	spaceID int64,
	source string,
	destination string,
) *http.Request {
	t.Helper()

	payload := map[string]interface{}{
		"sources": []string{source},
		"destination": map[string]interface{}{
			"spaceId": spaceID,
			"path":    destination,
		},
	}
	if conflictPolicy != "" {
		payload["conflictPolicy"] = conflictPolicy
	}

	body, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("failed to marshal payload: %v", err)
	}

	req := httptest.NewRequest(http.MethodPost, "/api/spaces/1/files/"+op, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req = req.WithContext(auth.WithClaims(req.Context(), &auth.Claims{Username: "tester"}))
	return req
}

func decodeTransferResponse(t *testing.T, rec *httptest.ResponseRecorder) transferResponsePayload {
	t.Helper()

	var payload transferResponsePayload
	if err := json.NewDecoder(rec.Body).Decode(&payload); err != nil {
		t.Fatalf("failed to decode transfer response: %v", err)
	}
	return payload
}

func TestHandleFileTransfer_ConflictPolicies(t *testing.T) {
	setup := func(t *testing.T) (*Handler, string) {
		t.Helper()

		spaceRoot := t.TempDir()
		store := &fakeUploadSpaceStore{
			spacesByID: map[int64]*space.Space{
				1: {
					ID:        1,
					SpaceName: "Transfer",
					SpacePath: spaceRoot,
				},
			},
		}

		handler := NewHandler(space.NewService(store), nil, &allowAllSpaceAccessService{})
		return handler, spaceRoot
	}

	writeFixture := func(t *testing.T, root string) {
		t.Helper()

		srcDir := filepath.Join(root, "src")
		dstDir := filepath.Join(root, "dst")
		if err := os.MkdirAll(srcDir, 0o755); err != nil {
			t.Fatalf("failed to create src dir: %v", err)
		}
		if err := os.MkdirAll(dstDir, 0o755); err != nil {
			t.Fatalf("failed to create dst dir: %v", err)
		}
		if err := os.WriteFile(filepath.Join(srcDir, "a.txt"), []byte("from-src"), 0o644); err != nil {
			t.Fatalf("failed to write source file: %v", err)
		}
		if err := os.WriteFile(filepath.Join(dstDir, "a.txt"), []byte("from-dst"), 0o644); err != nil {
			t.Fatalf("failed to write destination file: %v", err)
		}
	}

	run := func(t *testing.T, op string, conflictPolicy string) transferResponsePayload {
		t.Helper()

		handler, root := setup(t)
		writeFixture(t, root)

		req := newTransferRequest(t, op, conflictPolicy, 1, "src/a.txt", "dst")
		rec := httptest.NewRecorder()
		var webErr *web.Error
		if op == "move" {
			webErr = handler.handleFileMove(rec, req, 1)
		} else {
			webErr = handler.handleFileCopy(rec, req, 1)
		}
		if webErr != nil {
			t.Fatalf("unexpected web error: %+v", webErr)
		}

		resp := decodeTransferResponse(t, rec)

		srcPath := filepath.Join(root, "src", "a.txt")
		dstPath := filepath.Join(root, "dst", "a.txt")
		renamedPath := filepath.Join(root, "dst", "a (1).txt")

		switch conflictPolicy {
		case "":
			if len(resp.Failed) != 1 || resp.Failed[0].Code != fileConflictCodeDestinationExists {
				t.Fatalf("expected destination_exists failure, got %+v", resp.Failed)
			}
			if len(resp.Succeeded) != 0 {
				t.Fatalf("expected no success, got %v", resp.Succeeded)
			}
			if len(resp.Skipped) != 0 {
				t.Fatalf("expected no skipped, got %v", resp.Skipped)
			}
			if _, err := os.Stat(srcPath); err != nil {
				t.Fatalf("source must remain on conflict: %v", err)
			}
			dstContent, err := os.ReadFile(dstPath)
			if err != nil {
				t.Fatalf("failed to read destination file: %v", err)
			}
			if string(dstContent) != "from-dst" {
				t.Fatalf("destination should remain original, got %q", string(dstContent))
			}
		case "overwrite":
			if len(resp.Failed) != 0 {
				t.Fatalf("expected no failure, got %+v", resp.Failed)
			}
			if len(resp.Succeeded) != 1 {
				t.Fatalf("expected one success, got %v", resp.Succeeded)
			}
			dstContent, err := os.ReadFile(dstPath)
			if err != nil {
				t.Fatalf("failed to read overwritten destination: %v", err)
			}
			if string(dstContent) != "from-src" {
				t.Fatalf("destination should be overwritten with source content, got %q", string(dstContent))
			}
			if op == "move" {
				if _, err := os.Stat(srcPath); !os.IsNotExist(err) {
					t.Fatalf("source should be removed after move overwrite, err=%v", err)
				}
			} else {
				if _, err := os.Stat(srcPath); err != nil {
					t.Fatalf("source should remain after copy overwrite, err=%v", err)
				}
			}
		case "rename":
			if len(resp.Failed) != 0 {
				t.Fatalf("expected no failure, got %+v", resp.Failed)
			}
			if len(resp.Succeeded) != 1 {
				t.Fatalf("expected one success, got %v", resp.Succeeded)
			}
			renamedContent, err := os.ReadFile(renamedPath)
			if err != nil {
				t.Fatalf("failed to read renamed destination file: %v", err)
			}
			if string(renamedContent) != "from-src" {
				t.Fatalf("renamed destination should contain source content, got %q", string(renamedContent))
			}
			if op == "move" {
				if _, err := os.Stat(srcPath); !os.IsNotExist(err) {
					t.Fatalf("source should be removed after move rename, err=%v", err)
				}
			} else {
				if _, err := os.Stat(srcPath); err != nil {
					t.Fatalf("source should remain after copy rename, err=%v", err)
				}
			}
		case "skip":
			if len(resp.Failed) != 0 {
				t.Fatalf("expected no failure, got %+v", resp.Failed)
			}
			if len(resp.Succeeded) != 0 {
				t.Fatalf("expected no success for skip, got %v", resp.Succeeded)
			}
			if len(resp.Skipped) != 1 || resp.Skipped[0] != "src/a.txt" {
				t.Fatalf("expected one skipped source, got %v", resp.Skipped)
			}
			if _, err := os.Stat(srcPath); err != nil {
				t.Fatalf("source should remain after skip, err=%v", err)
			}
			dstContent, err := os.ReadFile(dstPath)
			if err != nil {
				t.Fatalf("failed to read destination file after skip: %v", err)
			}
			if string(dstContent) != "from-dst" {
				t.Fatalf("destination should remain original after skip, got %q", string(dstContent))
			}
		}

		return resp
	}

	for _, op := range []string{"move", "copy"} {
		t.Run(op+"_conflict_without_policy", func(t *testing.T) {
			run(t, op, "")
		})
		t.Run(op+"_overwrite", func(t *testing.T) {
			run(t, op, "overwrite")
		})
		t.Run(op+"_rename", func(t *testing.T) {
			run(t, op, "rename")
		})
		t.Run(op+"_skip", func(t *testing.T) {
			run(t, op, "skip")
		})
	}
}

func TestHandleFileCopy_SameDestinationWithOverwriteDoesNotDeleteSource(t *testing.T) {
	spaceRoot := t.TempDir()
	store := &fakeUploadSpaceStore{
		spacesByID: map[int64]*space.Space{
			1: {
				ID:        1,
				SpaceName: "Transfer",
				SpacePath: spaceRoot,
			},
		},
	}

	handler := NewHandler(space.NewService(store), nil, &allowAllSpaceAccessService{})

	srcDir := filepath.Join(spaceRoot, "src")
	if err := os.MkdirAll(srcDir, 0o755); err != nil {
		t.Fatalf("failed to create src dir: %v", err)
	}

	srcPath := filepath.Join(srcDir, "a.txt")
	if err := os.WriteFile(srcPath, []byte("from-src"), 0o644); err != nil {
		t.Fatalf("failed to write source file: %v", err)
	}

	req := newTransferRequest(t, "copy", "overwrite", 1, "src/a.txt", "src")
	rec := httptest.NewRecorder()
	webErr := handler.handleFileCopy(rec, req, 1)
	if webErr != nil {
		t.Fatalf("unexpected web error: %+v", webErr)
	}

	resp := decodeTransferResponse(t, rec)
	if len(resp.Succeeded) != 0 {
		t.Fatalf("expected no success, got %v", resp.Succeeded)
	}
	if len(resp.Skipped) != 0 {
		t.Fatalf("expected no skipped, got %v", resp.Skipped)
	}
	if len(resp.Failed) != 1 {
		t.Fatalf("expected one failure, got %+v", resp.Failed)
	}
	if resp.Failed[0].Code != fileConflictCodeSameDestination {
		t.Fatalf("expected same_destination code, got %+v", resp.Failed[0])
	}

	content, err := os.ReadFile(srcPath)
	if err != nil {
		t.Fatalf("source file should remain after same-destination copy conflict: %v", err)
	}
	if string(content) != "from-src" {
		t.Fatalf("source content should remain unchanged, got %q", string(content))
	}
}

func TestMoveWithDestinationSwap_RestoresDestinationWhenMoveFails(t *testing.T) {
	root := t.TempDir()
	destPath := filepath.Join(root, "dest.txt")
	if err := os.WriteFile(destPath, []byte("original-destination"), 0o644); err != nil {
		t.Fatalf("failed to write destination fixture: %v", err)
	}

	missingSource := filepath.Join(root, "missing-source.txt")
	err := renameBetween(spaceTree(root), missingSource, spaceTree(root), destPath, true)
	if err == nil {
		t.Fatalf("expected moveWithDestinationSwap to fail for missing source")
	}

	content, readErr := os.ReadFile(destPath)
	if readErr != nil {
		t.Fatalf("destination should be restored after failed move overwrite: %v", readErr)
	}
	if string(content) != "original-destination" {
		t.Fatalf("destination content should remain unchanged, got %q", string(content))
	}

	backupMatches, globErr := filepath.Glob(filepath.Join(root, ".dest.txt.cohesion-bak-*"))
	if globErr != nil {
		t.Fatalf("failed to inspect backup artifacts: %v", globErr)
	}
	if len(backupMatches) != 0 {
		t.Fatalf("unexpected backup artifacts remain: %v", backupMatches)
	}
}

func TestMoveAcrossFilesystems(t *testing.T) {
	check := func(t *testing.T, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	wantFile := func(t *testing.T, path, expected string) {
		t.Helper()
		data, err := os.ReadFile(path)
		if err != nil || string(data) != expected {
			t.Fatalf("read %s: %q, %v (want %q)", path, data, err, expected)
		}
	}
	wantAbsent := func(t *testing.T, path string) {
		t.Helper()
		if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("%s should be absent: %v", path, err)
		}
	}
	for _, tc := range []struct {
		name, policy string
		directory    bool
		conflict     bool
		symlink      bool
	}{
		{name: "regular file"},
		{name: "nested directory", directory: true},
		{name: "overwrite file", policy: "overwrite"},
		{name: "overwrite nonempty directory", policy: "overwrite", directory: true},
		{name: "concurrent destination conflict", conflict: true},
		{name: "failed copy preserves overwrite target", policy: "overwrite", directory: true, symlink: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, src, dst := newTransferQuotaSpaces(t)
			relative := "entry"
			if tc.directory {
				relative = filepath.Join("entry", "nested", "file")
			}
			srcFile := filepath.Join(src, relative)
			check(t, os.MkdirAll(filepath.Dir(srcFile), 0755))
			check(t, os.WriteFile(srcFile, []byte("new"), 0640))
			oldFile := filepath.Join(dst, "entry")
			if tc.policy == "overwrite" {
				if tc.directory {
					check(t, os.Mkdir(oldFile, 0755))
					oldFile = filepath.Join(oldFile, "old")
				}
				check(t, os.WriteFile(oldFile, []byte("old"), 0600))
			}
			if tc.symlink {
				if err := os.Symlink("nested/file", filepath.Join(src, "entry", "link")); err != nil {
					t.Skipf("symlink unavailable: %v", err)
				}
			}
			attempts := 0
			h.moveRename = func(_ *os.Root, from string, destination *os.Root, to string, replace bool) error {
				attempts++
				if from != "entry" || to != from || replace != (tc.policy == "overwrite") {
					t.Fatalf("unexpected move attempt: %q to %q, replace=%v", from, to, replace)
				}
				if tc.conflict {
					file, err := destination.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
					check(t, err)
					_, err = file.WriteString("old")
					check(t, err)
					check(t, file.Close())
				}
				return &os.LinkError{Op: "rename", Old: from, New: to, Err: syscall.EXDEV}
			}
			result := quotaTransfer(t, h, "move", 2, "", tc.policy, "entry")
			if attempts != 1 {
				t.Fatalf("expected native move attempt, got %d", attempts)
			}
			if tc.conflict || tc.symlink {
				if len(result.Failed) != 1 || len(result.Succeeded) != 0 {
					t.Fatalf("expected failed move: %+v", result)
				}
				if tc.conflict && result.Failed[0].Code != fileConflictCodeDestinationExists {
					t.Fatalf("expected destination conflict: %+v", result)
				}
				wantFile(t, srcFile, "new")
				wantFile(t, oldFile, "old")
				if tc.directory {
					wantAbsent(t, filepath.Join(dst, relative))
				}
			} else {
				if len(result.Succeeded) != 1 || len(result.Failed) != 0 {
					t.Fatalf("expected successful move: %+v", result)
				}
				wantFile(t, filepath.Join(dst, relative), "new")
				wantAbsent(t, filepath.Join(src, "entry"))
				if tc.directory && tc.policy == "overwrite" {
					wantAbsent(t, oldFile)
				}
			}
			entries, err := os.ReadDir(dst)
			check(t, err)
			if len(entries) != 1 || entries[0].Name() != "entry" {
				t.Fatalf("destination stage or backup remains: %v", entries)
			}
		})
	}
}

func TestCrossDeviceMoveReportsPublishedDestinationWhenSourceRemovalFails(t *testing.T) {
	h, src, dst := newTransferQuotaSpaces(t)
	srcFile := filepath.Join(src, "entry")
	if err := os.WriteFile(srcFile, []byte("data"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(src, 0500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(src, 0700) })
	if err := os.WriteFile(filepath.Join(src, "permission-probe"), nil, 0600); !errors.Is(err, os.ErrPermission) {
		t.Skip("current user or filesystem permits writes to a read-only directory")
	}
	h.moveRename = func(*os.Root, string, *os.Root, string, bool) error { return syscall.EXDEV }
	result := quotaTransfer(t, h, "move", 2, "", "", "entry")
	if len(result.Failed) != 1 || result.Failed[0].Reason != errMoveSourceRetained.Error() || len(result.Succeeded) != 0 {
		t.Fatalf("expected partial move to be reported: %+v", result)
	}
	for _, file := range []string{srcFile, filepath.Join(dst, "entry")} {
		data, err := os.ReadFile(file)
		if err != nil || string(data) != "data" {
			t.Fatalf("read %s: %q, %v", file, data, err)
		}
	}
}

func TestCopyPublishesEntireTreeAndPreservesExistingFile(t *testing.T) {
	root := t.TempDir()
	tree := spaceTree(root)
	source := filepath.Join(root, "report")
	target := filepath.Join(root, "copy")
	if err := os.Mkdir(source, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, "draft.txt"), []byte("draft"), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := copyBetween(ctx, tree, source, tree, target, false); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled copy: %v", err)
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("partial directory: %v", err)
	}
	if err := copyBetween(t.Context(), tree, source, tree, target, false); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "draft.txt"), []byte("local"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := copyBetween(t.Context(), tree, source, tree, target, false); !errors.Is(err, os.ErrExist) {
		t.Fatalf("existing copy: %v", err)
	}
	if data, err := os.ReadFile(filepath.Join(target, "draft.txt")); err != nil || string(data) != "local" {
		t.Fatalf("destination %q %v", data, err)
	}
	entries, err := os.ReadDir(root)
	if err != nil || len(entries) != 2 {
		t.Fatalf("staging cleanup: %v %v", entries, err)
	}
}
