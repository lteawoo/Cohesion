package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"taeu.kr/cohesion/internal/account"
	"taeu.kr/cohesion/internal/auth"
	"taeu.kr/cohesion/internal/browse"
	"taeu.kr/cohesion/internal/space"
)

type failedBrowseService struct{ cause error }

func (s failedBrowseService) ListSpaceDirectory(_ context.Context, _ string, path string, _ bool) ([]browse.FileInfo, error) {
	return nil, fmt.Errorf("fail to read directory: %w", &os.PathError{Op: "open", Path: path, Err: s.cause})
}

func TestHandleSpaceBrowseWrappedFilesystemErrors(t *testing.T) {
	t.Parallel()

	store := &fakeTransferSpaceStore{spacesByID: map[int64]*space.Space{
		1: {ID: 1, SpaceName: "Space", SpacePath: t.TempDir()},
	}}
	for _, tc := range []struct {
		cause   error
		code    int
		message string
	}{
		{syscall.EPERM, http.StatusForbidden, "Permission denied"},
		{syscall.EIO, http.StatusInternalServerError, "Failed to list directory"},
	} {
		h := NewHandler(space.NewService(store), failedBrowseService{tc.cause}, nil)
		req := httptest.NewRequest(http.MethodGet, "/api/spaces/1/browse", nil)
		got := h.handleSpaceBrowse(httptest.NewRecorder(), req, 1)
		if got == nil || got.Code != tc.code || got.Message != tc.message {
			t.Errorf("browse with %v: got %+v, want %d %q", tc.cause, got, tc.code, tc.message)
		}
	}
}

func TestLocalSpaceDirectoryFilter(t *testing.T) {
	root := t.TempDir()
	parent := filepath.Join(root, "상위")
	for _, name := range []string{"대상", ".hidden"} {
		if err := os.MkdirAll(filepath.Join(parent, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(parent, "note.txt"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	store := &fakeTransferSpaceStore{spacesByID: map[int64]*space.Space{
		1: {ID: 1, SpaceName: "Space", SpacePath: root},
	}}
	h := NewHandler(space.NewService(store), browse.NewServiceAt(""), nil)
	for _, tc := range []struct {
		query string
		count int
	}{
		{"path=상위", 2},
		{"path=상위&directoriesOnly=1", 1},
		{"path=상위/대상&directoriesOnly=1", 0},
	} {
		req := httptest.NewRequest(http.MethodGet, "/api/spaces/1/browse?"+tc.query, nil)
		rec := httptest.NewRecorder()
		if err := h.handleSpaceBrowse(rec, req, 1); err != nil {
			t.Fatal(err)
		}
		var files []browse.FileInfo
		if err := json.Unmarshal(rec.Body.Bytes(), &files); err != nil || files == nil || len(files) != tc.count {
			t.Fatalf("%s: %s", tc.query, rec.Body.String())
		}
		if tc.count == 1 && (!files[0].IsDir || files[0].Path != "상위/대상") {
			t.Fatalf("unexpected directory: %+v", files)
		}
	}
}

func TestSpaceBrowseRootDisappearsAndReturns(t *testing.T) {
	t.Parallel()

	h, accounts, db, _ := setupSpaceMembersHandler(t)
	defer db.Close()
	h.browseService = browse.NewServiceAt("")
	root := filepath.Join(t.TempDir(), "root")
	if err := os.MkdirAll(filepath.Join(root, "visible"), 0o755); err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	registered, err := h.spaceService.CreateSpace(ctx, &space.CreateSpaceRequest{SpaceName: "mounted", SpacePath: root})
	if err != nil {
		t.Fatal(err)
	}
	user, err := accounts.CreateUser(ctx, &account.CreateUserRequest{
		Username: "reader", Password: "reader-password", Nickname: "Reader", Role: account.RoleUser,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := accounts.ReplaceSpaceMembers(ctx, registered.ID, []*account.UserSpacePermission{
		{UserID: user.ID, SpaceID: registered.ID, Permission: account.PermissionRead},
	}); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	h.RegisterRoutes(mux)
	ctx = auth.WithClaims(ctx, &auth.Claims{Username: user.Username, UserID: user.ID})
	get := func(path string, status int, result any) {
		t.Helper()
		req := httptest.NewRequestWithContext(ctx, http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != status {
			t.Fatalf("GET %s: got %d (%s), want %d", path, rec.Code, rec.Body.String(), status)
		}
		if err := json.Unmarshal(rec.Body.Bytes(), result); err != nil {
			t.Fatal(err)
		}
	}
	browseURL := fmt.Sprintf("/api/spaces/%d/browse", registered.ID)
	checkContents := func() {
		t.Helper()
		var files []browse.FileInfo
		get(browseURL, http.StatusOK, &files)
		if len(files) != 1 || files[0].Path != "visible" || !files[0].IsDir {
			t.Fatalf("unexpected browse contents: %+v", files)
		}
	}
	checkContents()
	if err := os.Rename(root, root+"-detached"); err != nil {
		t.Fatal(err)
	}
	var failure map[string]string
	get(browseURL, http.StatusNotFound, &failure)
	if failure["error"] != "Directory not found" {
		t.Fatalf("unexpected browse error: %v", failure)
	}
	var spaces []spaceResponse
	get("/api/spaces", http.StatusOK, &spaces)
	if len(spaces) != 1 || spaces[0].ID != registered.ID {
		t.Fatalf("reader lost access to registered space: %+v", spaces)
	}
	if err := os.Rename(root+"-detached", root); err != nil {
		t.Fatal(err)
	}
	checkContents()
}

func TestSpaceUsageRetainsAvailableSpaces(t *testing.T) {
	available := t.TempDir()
	if err := os.WriteFile(filepath.Join(available, "usage.txt"), []byte("12"), 0600); err != nil {
		t.Fatal(err)
	}
	store := &fakeQuotaSpaceStore{spacesByID: map[int64]*space.Space{
		1: {ID: 1, SpaceName: "available", SpacePath: available},
		2: {ID: 2, SpaceName: "offline", SpacePath: filepath.Join(t.TempDir(), "offline")},
	}}
	h := NewHandler(space.NewService(store), nil, &allowAllSpaceAccessService{})
	rec := httptest.NewRecorder()
	req := withClaims(httptest.NewRequest(http.MethodGet, "/api/spaces/usage", nil), "tester")
	if err := h.handleSpaceUsage(rec, req); err != nil {
		t.Fatal(err)
	}
	var entries []spaceUsageResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &entries); err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 || entries[0].UsedBytes != 2 || entries[0].Unavailable || !entries[1].Unavailable {
		t.Fatalf("usage: %+v", entries)
	}
	unlimited, offline := entries[0], entries[1]
	if unlimited.QuotaBytes != nil || unlimited.AvailableBytes != nil ||
		unlimited.FileBytes == nil || *unlimited.FileBytes != 2 ||
		unlimited.TrashBytes == nil || *unlimited.TrashBytes != 0 ||
		unlimited.ReservedBytes == nil || *unlimited.ReservedBytes != 0 {
		t.Fatalf("unlimited usage: %s", rec.Body.String())
	}
	if offline.FileBytes != nil || offline.TrashBytes != nil || offline.ReservedBytes != nil || offline.AvailableBytes != nil {
		t.Fatalf("offline usage must be unknown: %s", rec.Body.String())
	}
	if _, err := time.Parse(http.TimeFormat, unlimited.ScannedAt); err != nil {
		t.Fatalf("legacy scannedAt format changed: %v", err)
	}

	access := &fakeSpaceAccessService{allowed: false}
	h.accountService = access
	rec = httptest.NewRecorder()
	if err := h.handleSpaceUsage(rec, req); err != nil {
		t.Fatal(err)
	}
	if !access.called || access.gotPermissionReq != account.PermissionRead || rec.Body.String() != "[]\n" {
		t.Fatalf("usage leaked to an account without access: %s", rec.Body.String())
	}
}

func TestSpaceUsageReflectsQuotaLoweredDuringReservation(t *testing.T) {
	root := t.TempDir()
	trash := filepath.Join(root, space.TrashDirectoryName, "deleted-folder")
	if err := os.MkdirAll(trash, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(trash, "file"), []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	limit := int64(10)
	sp := &space.Space{ID: 1, SpaceName: "Limited", SpacePath: root, QuotaBytes: &limit}
	h := NewHandler(space.NewService(&fakeQuotaSpaceStore{spacesByID: map[int64]*space.Space{1: sp}}), nil, nil)
	ctx := t.Context()
	if err := h.quotaService.ReserveProtocolWrite(ctx, sp.ID, "in-progress", 2); err != nil {
		t.Fatal(err)
	}
	limit = 4
	usage, err := h.readSpaceUsage(ctx, sp.ID)
	if err != nil || usage.UsedBytes != 3 || usage.OverQuota || *usage.AvailableBytes != 0 || *usage.ReservedBytes != 2 || *usage.TrashBytes != 3 {
		t.Fatalf("after limit drop below reservation: %+v %v", usage, err)
	}
	limit = 0
	usage, err = h.readSpaceUsage(ctx, sp.ID)
	if err != nil || !usage.OverQuota || *usage.AvailableBytes != 0 {
		t.Fatalf("after limit drop below committed bytes: %+v %v", usage, err)
	}
}
