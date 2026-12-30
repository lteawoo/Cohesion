package handler

import (
	"context"
	"encoding/json"
	"fmt"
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
	h.SetFileRequestAccess(func(context.Context, int64, int64) (bool, error) { return false, nil })
	if h.moveStorageFile(r, j, copyFile, keeper) {
		t.Fatal("revoked role permission")
	}
	h.SetFileRequestAccess(nil)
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
	summary := request("GET", "?summary=1", "", 1, 200)
	if _, found := summary["report"]; found || summary["id"] != started["id"] || summary["state"] != "ready" {
		t.Fatal(summary)
	}
	request("DELETE", "?id=previous", "", 1, 409)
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
	next := report.afterMove([]int{1}, nil)
	if len(next.Files) != 2 || next.Files[0].Group != 1 || next.Spaces[0].Usage.TrashBytes != 10 {
		t.Fatal(next)
	}
	last := next.afterMove([]int{1}, nil)
	if len(last.Files) != 1 || last.Files[0].Group != 0 || !last.Files[0].Keep || last.Spaces[0].Usage.TrashBytes != 20 || report.Spaces[0].Usage.TrashBytes != 0 {
		t.Fatal(last)
	}
}

func TestStorageKeeperOverride(t *testing.T) {
	h, root, access := personalLibraryFixture(t)
	h.trashService = space.NewTrashService(newFakeTrashStore())
	for _, name := range []string{"backup.txt", "a.txt", "b.txt", "single.txt"} {
		data := "same"
		if name == "single.txt" {
			data = "different"
		}
		if err := os.WriteFile(filepath.Join(root, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	stopped := make(chan struct{})
	go func() { defer close(stopped); h.libraryIndex.Run(ctx) }()
	defer func() { cancel(); <-stopped }()
	job := &storageJob{id: "review", roots: map[int64]string{1: root}, state: "ready", cancel: func() {}}
	for deadline := time.Now().Add(5 * time.Second); ; {
		report, err := h.scanStorage(ctx, job)
		if err == nil && len(report.Files) == 4 {
			job.report = report
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("scan %v %v", err, report)
		}
		time.Sleep(30 * time.Millisecond)
	}
	h.storage.byUser = map[int64]*storageJob{1: job}
	files := map[string]int{}
	for i, f := range job.report.Files {
		files[f.Path] = i
	}
	original, newKeeper, third, single := files["backup.txt"], files["a.txt"], files["b.txt"], files["single.txt"]
	call := func(items, keepers string, status int) string {
		t.Helper()
		body := fmt.Sprintf(`{"id":"review.0","items":[%s],"keepers":[%s]}`, items, keepers)
		req := httptest.NewRequest("POST", "/api/library/storage/trash", strings.NewReader(body)).WithContext(auth.WithClaims(ctx, &auth.Claims{Username: "reader", UserID: 1}))
		w := httptest.NewRecorder()
		err := h.handleStorageTrash(w, req)
		if err != nil {
			if err.Code != status {
				t.Fatalf("want %d, got %v", status, err)
			}
		} else if status != 200 {
			t.Fatalf("want %d, got %s", status, w.Body.String())
		}
		return w.Body.String()
	}
	src, dst := fmt.Sprint(original), fmt.Sprint(newKeeper)
	for _, bad := range []string{src, "null", "-1", "4", fmt.Sprint(single), dst + "," + fmt.Sprint(third)} {
		call(src+","+fmt.Sprint(single), bad, 400)
	}
	call("null", dst, 400)
	call(fmt.Sprint(single), dst, 400)
	access.allowedBySpace[1] = false
	call(src, dst, 409)
	access.allowedBySpace[1] = true
	old := job.report
	stamp := old.Files[newKeeper].Modified
	replace := func(data string) {
		path := filepath.Join(root, "a.txt")
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, stamp, stamp); err != nil {
			t.Fatal(err)
		}
	}
	replace("fake")
	if result := call(src, dst, 200); !strings.Contains(result, `"skipped":[`+src+"]") {
		t.Fatal(result)
	}
	replace("same")
	if result := call(src, dst, 200); !strings.Contains(result, `"moved":[`+src+"]") {
		t.Fatal(result)
	}
	call(src, dst, 409)
	if !old.Files[original].Keep || old.Files[newKeeper].Keep || len(job.report.Files) != 3 {
		t.Fatal("snapshot mutation")
	}
	for _, f := range job.report.Files {
		if f.Keep != (f.Path == "a.txt") {
			t.Fatalf("wrong keeper: %v", f)
		}
		if _, err := os.Stat(filepath.Join(root, f.Path)); err != nil {
			t.Fatal(err)
		}
	}
}
