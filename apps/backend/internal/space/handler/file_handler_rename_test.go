package handler

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func requestFileRename(t *testing.T, handler *Handler, source, destination string) int {
	t.Helper()
	req := newJSONRequestWithClaims(t, http.MethodPost, "/api/spaces/1/files/rename", map[string]string{
		"path": source, "newName": destination,
	})
	rec := httptest.NewRecorder()
	if err := handler.handleSpaceByID(rec, req); err != nil {
		return err.Code
	}
	return rec.Code
}

func checkRenameContent(t *testing.T, path, expected string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil || string(data) != expected {
		t.Fatalf("read %s = %q, %v; want %q", path, data, err, expected)
	}
}

func TestFileRenamePreservesExistingDestination(t *testing.T) {
	for _, tc := range []struct {
		name      string
		sourceDir bool
		targetDir bool
	}{
		{"file to file", false, false},
		{"file to directory", false, true},
		{"directory to file", true, false},
		{"directory to empty directory", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			handler, root := setupTrashHandler(t)
			source := filepath.Join(root, "source")
			if tc.sourceDir {
				if err := os.Mkdir(source, 0o755); err != nil {
					t.Fatal(err)
				}
				source = filepath.Join(source, "child")
			}
			if err := os.WriteFile(source, []byte("source content"), 0o600); err != nil {
				t.Fatal(err)
			}
			target := filepath.Join(root, "target")
			if tc.targetDir {
				if err := os.Mkdir(target, 0o755); err != nil {
					t.Fatal(err)
				}
			} else if err := os.WriteFile(target, []byte("target content"), 0o600); err != nil {
				t.Fatal(err)
			}
			if status := requestFileRename(t, handler, "source", "target"); status != http.StatusConflict {
				t.Fatalf("status = %d, want 409", status)
			}
			checkRenameContent(t, source, "source content")
			if tc.targetDir {
				entries, err := os.ReadDir(target)
				if err != nil || len(entries) != 0 {
					t.Fatalf("read target directory = %v, %v; want empty directory", entries, err)
				}
			} else {
				checkRenameContent(t, target, "target content")
			}
		})
	}
}

func TestFileRenameDirectory(t *testing.T) {
	handler, root := setupTrashHandler(t)
	// Exercise a path longer than the Windows MAX_PATH limit.
	parent := filepath.Join(strings.Repeat("a", 130), strings.Repeat("b", 130))
	source := filepath.Join(parent, "원본")
	if err := os.MkdirAll(filepath.Join(root, source), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, source, "child"), []byte("contents"), 0o600); err != nil {
		t.Fatal(err)
	}
	if status := requestFileRename(t, handler, source, "새 이름"); status != http.StatusOK {
		t.Fatalf("status = %d, want 200", status)
	}
	if _, err := os.Stat(filepath.Join(root, source)); !os.IsNotExist(err) {
		t.Fatalf("stat renamed directory = %v; want not found", err)
	}
	checkRenameContent(t, filepath.Join(root, parent, "새 이름", "child"), "contents")
}

func TestFileRenameConcurrentDestination(t *testing.T) {
	handler, root := setupTrashHandler(t)
	const count = 8
	statuses := make([]int, count)
	start := make(chan struct{})
	for i := range statuses {
		name := fmt.Sprintf("source-%d", i)
		if err := os.WriteFile(filepath.Join(root, name), []byte(name), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var wg sync.WaitGroup
	for i := range statuses {
		wg.Go(func() {
			<-start
			statuses[i] = requestFileRename(t, handler, fmt.Sprintf("source-%d", i), "winner")
		})
	}
	close(start)
	wg.Wait()
	winners := 0
	for i, status := range statuses {
		source := fmt.Sprintf("source-%d", i)
		switch status {
		case http.StatusOK:
			winners++
			checkRenameContent(t, filepath.Join(root, "winner"), source)
			if _, err := os.Stat(filepath.Join(root, source)); !os.IsNotExist(err) {
				t.Fatalf("stat renamed source %s = %v; want not found", source, err)
			}
		case http.StatusConflict:
			checkRenameContent(t, filepath.Join(root, source), source)
		default:
			t.Fatalf("%s status = %d", source, status)
		}
	}
	if winners != 1 {
		t.Fatalf("successful renames = %d, want 1", winners)
	}
}
