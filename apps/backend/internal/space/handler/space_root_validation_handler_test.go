package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"taeu.kr/cohesion/internal/browse"
	browsehandler "taeu.kr/cohesion/internal/browse/handler"
	"taeu.kr/cohesion/internal/space"
)

type fakeCreateSpaceStore struct {
	spacesByName map[string]*space.Space
	createCalls  int
}

func (f *fakeCreateSpaceStore) GetAll(context.Context) ([]*space.Space, error) {
	return nil, errors.New("not implemented")
}

func (f *fakeCreateSpaceStore) GetByName(_ context.Context, name string) (*space.Space, error) {
	item, ok := f.spacesByName[name]
	if !ok {
		return nil, errors.New("space not found")
	}
	return cloneSpace(item), nil
}

func (f *fakeCreateSpaceStore) GetByID(context.Context, int64) (*space.Space, error) {
	return nil, errors.New("not implemented")
}

func (f *fakeCreateSpaceStore) Create(_ context.Context, req *space.CreateSpaceRequest) (*space.Space, error) {
	f.createCalls++
	return &space.Space{
		ID:        int64(f.createCalls),
		SpaceName: req.SpaceName,
		SpacePath: req.SpacePath,
	}, nil
}

func (f *fakeCreateSpaceStore) Delete(context.Context, int64) error {
	return errors.New("not implemented")
}

func TestHandleValidateSpaceRootReturnsStructuredResult(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	filePath := filepath.Join(root, "note.txt")
	if err := os.WriteFile(filePath, []byte("hello"), 0o644); err != nil {
		t.Fatalf("failed to create file: %v", err)
	}

	tests := []struct {
		name          string
		path          string
		expectedCode  space.SpaceRootValidationCode
		expectedValid bool
	}{
		{
			name:          "valid directory",
			path:          root,
			expectedCode:  space.SpaceRootValidationCodeValid,
			expectedValid: true,
		},
		{
			name:          "missing path",
			path:          filepath.Join(root, "missing"),
			expectedCode:  space.SpaceRootValidationCodeNotFound,
			expectedValid: false,
		},
		{
			name:          "not a directory",
			path:          filePath,
			expectedCode:  space.SpaceRootValidationCodeNotDirectory,
			expectedValid: false,
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			handler := NewHandler(space.NewService(&fakeCreateSpaceStore{}), nil, nil)
			body := bytes.NewBufferString(`{"space_path":"` + tc.path + `"}`)
			req := httptest.NewRequest(http.MethodPost, "/api/spaces/validate-root", body)
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()

			if webErr := handler.handleValidateSpaceRoot(rec, req); webErr != nil {
				t.Fatalf("unexpected web error: %+v", webErr)
			}
			if rec.Code != http.StatusOK {
				t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
			}

			var resp space.SpaceRootValidationResult
			if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
				t.Fatalf("failed to decode response: %v", err)
			}
			if resp.Code != tc.expectedCode {
				t.Fatalf("expected code %q, got %q", tc.expectedCode, resp.Code)
			}
			if resp.Valid != tc.expectedValid {
				t.Fatalf("expected valid=%t, got %#v", tc.expectedValid, resp)
			}
		})
	}
}

func TestSpaceRootStorageOverlapDoesNotBlockBrowsing(t *testing.T) {
	home := t.TempDir()
	storage := filepath.Join(home, ".cohesion", "transfers")
	snapshots := filepath.Join(storage, "snapshots")
	documents := filepath.Join(home, "Documents")
	for _, dir := range []string{snapshots, documents} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	canonicalStorage, err := filepath.EvalSymlinks(storage)
	if err != nil {
		t.Fatal(err)
	}

	store := &fakeCreateSpaceStore{}
	service := space.NewService(store)
	service.SetDownloadStorage(canonicalStorage)
	router := http.NewServeMux()
	browsehandler.NewHandler(browse.NewServiceAt(""), service).RegisterRoutes(router)
	NewHandler(service, nil, nil).RegisterRoutes(router)

	list := httptest.NewRecorder()
	router.ServeHTTP(list, httptest.NewRequest(http.MethodGet, "/api/browse?path="+url.QueryEscape(home), nil))
	var folders []browse.FileInfo
	if err := json.NewDecoder(list.Body).Decode(&folders); err != nil {
		t.Fatal(err)
	}
	if list.Code != http.StatusOK || len(folders) != 1 || folders[0].Name != "Documents" || !folders[0].IsDir {
		t.Fatalf("expected Documents to remain browsable, got %d and %#v", list.Code, folders)
	}

	const overlapCode space.SpaceRootValidationCode = "reserved_storage_overlap"
	type testCase struct {
		name       string
		path       string
		code       space.SpaceRootValidationCode
		createCode int
	}
	tests := []testCase{
		{"ancestor", home, overlapCode, http.StatusForbidden},
		{"storage", storage, overlapCode, http.StatusForbidden},
		{"descendant", snapshots, overlapCode, http.StatusForbidden},
		{"independent folder", documents, space.SpaceRootValidationCodeValid, http.StatusCreated},
	}
	if runtime.GOOS == "windows" {
		volume := filepath.VolumeName(home)
		if volume == "" {
			t.Fatalf("expected a Windows volume for the temporary directory %q", home)
		}
		driveRoot := volume + string(filepath.Separator)
		tests = append(tests, testCase{"Windows volume root", driveRoot, overlapCode, http.StatusForbidden})
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			body, err := json.Marshal(space.CreateSpaceRequest{SpaceName: tc.name, SpacePath: tc.path})
			if err != nil {
				t.Fatal(err)
			}

			preflight := httptest.NewRecorder()
			router.ServeHTTP(preflight, httptest.NewRequest(http.MethodPost, "/api/spaces/validate-root", bytes.NewReader(body)))
			var result space.SpaceRootValidationResult
			if err := json.NewDecoder(preflight.Body).Decode(&result); err != nil {
				t.Fatal(err)
			}
			if preflight.Code != http.StatusOK || result.Code != tc.code || result.Valid != (tc.createCode == http.StatusCreated) {
				t.Errorf("expected preflight 200 with %q, got %d and %#v", tc.code, preflight.Code, result)
			}

			create := httptest.NewRecorder()
			router.ServeHTTP(create, httptest.NewRequest(http.MethodPost, "/api/spaces", bytes.NewReader(body)))
			if create.Code != tc.createCode {
				t.Fatalf("expected create status %d, got %d: %s", tc.createCode, create.Code, create.Body)
			}
			if tc.createCode == http.StatusForbidden {
				var failure spaceRootValidationErrorResponse
				if err := json.NewDecoder(create.Body).Decode(&failure); err != nil {
					t.Fatal(err)
				}
				if failure.Code != tc.code || failure.Error != result.Message {
					t.Errorf("expected matching root rejection, got %#v", failure)
				}
			}
		})
	}
	if store.createCalls != 1 {
		t.Fatalf("expected only Documents to be created, got %d creation attempts", store.createCalls)
	}
}

func TestHandleValidateSpaceRootReturnsPermissionDeniedResult(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("permission-denied directory semantics differ on Windows")
	}

	root := filepath.Join(t.TempDir(), "private")
	if err := os.Mkdir(root, 0o755); err != nil {
		t.Fatalf("failed to create directory: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "child.txt"), []byte("secret"), 0o644); err != nil {
		t.Fatalf("failed to create child file: %v", err)
	}
	if err := os.Chmod(root, 0o000); err != nil {
		t.Fatalf("failed to remove directory permissions: %v", err)
	}
	t.Cleanup(func() {
		_ = os.Chmod(root, 0o755)
	})

	handler := NewHandler(space.NewService(&fakeCreateSpaceStore{}), nil, nil)
	body := bytes.NewBufferString(`{"space_path":"` + root + `"}`)
	req := httptest.NewRequest(http.MethodPost, "/api/spaces/validate-root", body)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()

	if webErr := handler.handleValidateSpaceRoot(rec, req); webErr != nil {
		t.Fatalf("unexpected web error: %+v", webErr)
	}

	var resp space.SpaceRootValidationResult
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if resp.Valid {
		t.Fatalf("expected invalid result, got %#v", resp)
	}
	if resp.Code != space.SpaceRootValidationCodePermissionDenied {
		t.Fatalf("expected code %q, got %q", space.SpaceRootValidationCodePermissionDenied, resp.Code)
	}
}

func TestHandleCreateSpaceRevalidatesUnreadableRoot(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("permission-denied directory semantics differ on Windows")
	}

	root := filepath.Join(t.TempDir(), "space-root")
	if err := os.Mkdir(root, 0o755); err != nil {
		t.Fatalf("failed to create directory: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "child.txt"), []byte("hello"), 0o644); err != nil {
		t.Fatalf("failed to create child file: %v", err)
	}

	store := &fakeCreateSpaceStore{
		spacesByName: map[string]*space.Space{},
	}
	service := space.NewService(store)

	result, err := service.ValidateSpaceRoot(context.Background(), root)
	if err != nil {
		t.Fatalf("expected preflight validation to succeed, got %v", err)
	}
	if !result.Valid {
		t.Fatalf("expected preflight validation to be valid, got %#v", result)
	}

	if err := os.Chmod(root, 0o000); err != nil {
		t.Fatalf("failed to remove directory permissions: %v", err)
	}
	t.Cleanup(func() {
		_ = os.Chmod(root, 0o755)
	})

	handler := NewHandler(service, nil, nil)
	req := httptest.NewRequest(http.MethodPost, "/api/spaces", bytes.NewBufferString(`{"space_name":"Docs","space_path":"`+root+`"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()

	if webErr := handler.handleCreateSpace(rec, req); webErr != nil {
		t.Fatalf("unexpected web error: %+v", webErr)
	}
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
	if store.createCalls != 0 {
		t.Fatalf("expected store.Create not to be called, got %d", store.createCalls)
	}

	var resp struct {
		Error string                        `json:"error"`
		Code  space.SpaceRootValidationCode `json:"code"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if resp.Code != space.SpaceRootValidationCodePermissionDenied {
		t.Fatalf("expected code %q, got %q", space.SpaceRootValidationCodePermissionDenied, resp.Code)
	}
	if resp.Error == "" {
		t.Fatal("expected error message")
	}
}
