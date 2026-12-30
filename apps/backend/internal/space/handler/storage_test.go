package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"taeu.kr/cohesion/internal/auth"
	"taeu.kr/cohesion/internal/space"
)

func TestStorageReview(t *testing.T) {
	h, dir, access := personalLibraryFixture(t)
	h.trashService = space.NewTrashService(newFakeTrashStore())
	data := strings.Repeat("a", 100000)
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("backup.bin", data)
	write("copy.bin", data)
	write("different.bin", data[:50000]+"b"+data[50001:])
	ctx, cancel := context.WithCancel(t.Context())
	stopped := make(chan struct{})
	go func() { defer close(stopped); h.libraryIndex.Run(ctx) }()
	defer func() { cancel(); <-stopped }()
	j := &storageJob{roots: map[int64]string{1: dir}}
	var report *storageReport
	var err error
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); {
		report, err = h.scanStorage(ctx, j)
		if err == nil && len(report.Files) == 3 {
			break
		}
		time.Sleep(30 * time.Millisecond)
	}
	if err != nil || report == nil || len(report.Files) != 3 {
		t.Fatalf("scan %v %v", err, report)
	}
	if days := report.Spaces[0].History; len(days) != 1 || days[0].Bytes != 300000 {
		t.Fatalf("history %v", days)
	}
	byName := map[string]*storageFile{}
	for i := range report.Files {
		f := &report.Files[i]
		byName[f.Path] = f
	}
	keeper, copyFile := byName["backup.bin"], byName["copy.bin"]
	if keeper.Group == 0 || !keeper.Keep || keeper.Group != copyFile.Group || copyFile.Keep || byName["different.bin"].Group != 0 {
		t.Fatal("incorrect group")
	}
	r := httptest.NewRequest("POST", "/api/library/storage/trash", nil).WithContext(auth.WithClaims(ctx, &auth.Claims{Username: "reader", UserID: 1}))
	if h.moveStorageFile(r, j, keeper, copyFile) {
		t.Fatal("keeper removed")
	}
	access.allowedBySpace[1] = false
	if h.moveStorageFile(r, j, copyFile, keeper) {
		t.Fatal("revoked access")
	}
	access.allowedBySpace[1] = true
	write("backup.bin", "changed")
	if h.moveStorageFile(r, j, copyFile, keeper) {
		t.Fatal("keeper changed")
	}
	write("backup.bin", data)
	if err = os.Chtimes(filepath.Join(dir, "backup.bin"), keeper.Modified, keeper.Modified); err != nil {
		t.Fatal(err)
	}
	if !h.moveStorageFile(r, j, copyFile, keeper) {
		t.Fatal("move failed")
	}
	if _, err = os.Stat(filepath.Join(dir, "copy.bin")); !os.IsNotExist(err) {
		t.Fatal("not moved")
	}
	if items, err := h.trashService.ListTrashItems(ctx, 1); err != nil || len(items) != 1 {
		t.Fatalf("trash %v %v", items, err)
	}
}

func TestStorageJobIsolation(t *testing.T) {
	h, _, access := personalLibraryFixture(t)
	mux := http.NewServeMux()
	h.RegisterRoutes(mux)
	request := func(method, path, body string, user int64, status int) map[string]any {
		t.Helper()
		r := httptest.NewRequest(method, "/api/library/storage"+path, strings.NewReader(body))
		if user != 0 {
			r = r.WithContext(auth.WithClaims(r.Context(), &auth.Claims{UserID: user, Username: "reader"}))
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s %d %s", method, w.Code, w.Body.String())
		}
		if status != 200 {
			return nil
		}
		var result map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		return result
	}
	request("GET", "", "", 0, 401)
	started := request("POST", "", "", 1, 200)
	if started["state"] != "running" {
		t.Fatal(started)
	}
	if request("GET", "", "", 2, 200)["state"] != "idle" {
		t.Fatal("cross-account result")
	}
	for deadline := time.Now().Add(3 * time.Second); ; {
		result := request("GET", "", "", 1, 200)
		if result["state"] == "ready" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal(result)
		}
		time.Sleep(10 * time.Millisecond)
	}
	body := "{\"id\":\"" + started["id"].(string) + "\",\"items\":[0]}"
	request("POST", "/trash", body, 2, 409)
	access.allowedBySpace[1] = false
	request("POST", "/trash", body, 1, 409)
	if request("GET", "", "", 1, 200)["state"] != "idle" {
		t.Fatal("returned stale result")
	}
}

func TestReviewedFileCannotBecomeDirectory(t *testing.T) {
	h, root := setupTrashHandler(t)
	file := filepath.Join(root, "candidate")
	if err := os.WriteFile(file, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	expected, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Rename(file, file+".old"); err != nil {
		t.Fatal(err)
	}
	if err = os.Mkdir(file, 0700); err != nil {
		t.Fatal(err)
	}
	parent, err := os.OpenRoot(root)
	if err != nil {
		t.Fatal(err)
	}
	defer parent.Close()
	if _, err = h.trashService.MoveReviewedFile(t.Context(), &space.Space{ID: 1, SpacePath: root}, parent, "candidate", "reader", expected); err == nil {
		t.Fatal("replacement moved")
	}
	if info, err := os.Stat(file); err != nil || !info.IsDir() {
		t.Fatal("directory missing")
	}
}

func TestStorageAfterMove(t *testing.T) {
	report := storageReport{Files: make([]storageFile, 3), Spaces: []storageSpace{{ID: 1, Usage: &space.SpaceUsage{FileBytes: 30}}}}
	for i := range report.Files {
		f := &report.Files[i]
		f.SpaceID = 1
		f.Size = 10
		f.Group = 1
		f.Keep = i == 0
	}
	next := report.afterMove([]int{1})
	if len(next.Files) != 2 || next.Files[0].Group != 1 || next.Spaces[0].Usage.TrashBytes != 10 {
		t.Fatal(next)
	}
	last := next.afterMove([]int{1})
	if len(last.Files) != 1 || last.Files[0].Group != 0 || !last.Files[0].Keep || last.Spaces[0].Usage.TrashBytes != 20 || report.Spaces[0].Usage.TrashBytes != 0 {
		t.Fatal(last)
	}
}
