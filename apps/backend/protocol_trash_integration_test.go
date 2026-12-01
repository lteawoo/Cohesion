package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	ftpclient "github.com/jlaffaye/ftp"
	sftpclient "github.com/pkg/sftp"
	sshclient "golang.org/x/crypto/ssh"
	"taeu.kr/cohesion/internal/space"
)

func testProtocolTrash(
	t *testing.T,
	db *sql.DB,
	sp *space.Space,
	password string,
	ftpDial func() (*ftpclient.ServerConn, error),
	sshDial func(string, string) (*sshclient.Client, error),
	req func(*testing.T, string, string, string, string, string, map[string]string) (int, string, http.Header),
	serverURL string,
	browser *http.Client,
	restartHTTP func() *httptest.Server,
) {
	t.Helper()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	ftp, err := ftpDial()
	check(err)
	defer ftp.Quit()
	check(ftp.Login("writer", password))
	ssh, err := sshDial("writer", password)
	check(err)
	defer ssh.Close()
	sftp, err := sftpclient.NewClient(ssh)
	check(err)
	defer sftp.Close()
	noRead := filepath.Join(sp.SpacePath, "no-read-dir")
	check(os.Mkdir(noRead, 0700))
	defer func() { _ = os.Chmod(noRead, 0700) }()
	check(os.Chmod(noRead, 0))
	if _, err := os.ReadDir(noRead); errors.Is(err, os.ErrPermission) {
		if err := ftp.RemoveDir("/Visible/no-read-dir"); err == nil {
			t.Fatal("FTP RMD succeeded without being able to check directory contents")
		}
		if err := sftp.RemoveDirectory("/Visible/no-read-dir"); err == nil {
			t.Fatal("SFTP RMD succeeded without being able to check directory contents")
		}
		if info, err := os.Stat(noRead); err != nil || !info.IsDir() {
			t.Fatalf("unreadable directory was removed: %v", err)
		}
	}

	dav := func(method, path, body string, headers map[string]string) int {
		t.Helper()
		code, _, _ := req(t, method, "/dav/Visible/"+path, "writer", password, body, headers)
		return code
	}
	put := func(path, data string) {
		t.Helper()
		if code := dav("PUT", path, data, nil); code != http.StatusCreated {
			t.Fatalf("PUT %s returned %d", path, code)
		}
	}
	for _, name := range []string{"dav-recursive", "dav-recursive/deep"} {
		if code := dav("MKCOL", name, "", nil); code != http.StatusCreated {
			t.Fatalf("MKCOL %s returned %d", name, code)
		}
	}
	put("dav-recursive/deep/file.bin", "\x00\x01\x02 webdav payload")
	if code := dav("DELETE", "dav-recursive", "", nil); code != http.StatusNoContent {
		t.Fatalf("recursive DELETE returned %d", code)
	}
	put("copy-src.txt", "copy data")
	put("copy-dst.txt", "old data")
	if code := dav("COPY", "copy-src.txt", "", map[string]string{"Destination": serverURL + "/dav/Visible/copy-dst.txt", "Overwrite": "T"}); code != http.StatusNoContent {
		t.Fatalf("overwrite COPY returned %d", code)
	}
	if data, err := os.ReadFile(filepath.Join(sp.SpacePath, "copy-dst.txt")); err != nil || string(data) != "copy data" {
		t.Fatalf("COPY destination = %q, %v", data, err)
	}

	put("parallel.txt", "parallel")
	deleteResults := make(chan error, 2)
	go func() { deleteResults <- ftp.Delete("/Visible/parallel.txt") }()
	go func() { deleteResults <- sftp.Remove("/Visible/parallel.txt") }()
	first, second := <-deleteResults, <-deleteResults
	if (first == nil) == (second == nil) {
		t.Fatalf("parallel deletes should succeed exactly once, got %v and %v", first, second)
	}

	for _, name := range []string{"reject-ftp.txt", "reject-sftp.txt", "reject-dav.txt"} {
		put(name, name)
	}
	res, err := browser.Get(serverURL + "/api/search/files?q=reject-")
	check(err)
	var search struct{ Items []json.RawMessage }
	check(json.NewDecoder(res.Body).Decode(&search))
	res.Body.Close()
	if res.StatusCode != http.StatusOK || len(search.Items) != 3 {
		t.Fatalf("search setup status %d, matches %d", res.StatusCode, len(search.Items))
	}
	_, err = db.Exec(`CREATE TRIGGER fail_protocol_trash BEFORE INSERT ON trash_items
		WHEN NEW.original_path LIKE 'reject-%.txt' BEGIN SELECT RAISE(FAIL, 'injected trash metadata failure'); END`)
	check(err)
	if err := ftp.Delete("/Visible/reject-ftp.txt"); err == nil {
		t.Fatal("FTP DELETE succeeded despite failed metadata insert")
	}
	if err := sftp.Remove("/Visible/reject-sftp.txt"); err == nil {
		t.Fatal("SFTP REMOVE succeeded despite failed metadata insert")
	}
	if code := dav("DELETE", "reject-dav.txt", "", nil); code < 400 {
		t.Fatalf("WebDAV DELETE returned %d despite failed metadata insert", code)
	}
	for _, name := range []string{"reject-ftp.txt", "reject-sftp.txt", "reject-dav.txt", "seed.txt"} {
		want := name
		if name == "seed.txt" {
			want = "seed"
		}
		if data, err := os.ReadFile(filepath.Join(sp.SpacePath, name)); err != nil || string(data) != want {
			t.Errorf("%s after rejected delete = %q, %v", name, data, err)
		}
	}
	var dirty int
	check(db.QueryRow(`SELECT dirty FROM file_search_index_state WHERE space_id = ?`, sp.ID).Scan(&dirty))
	if dirty != 0 {
		t.Error("failed metadata insert changed search index state")
	}
	lockedDir := filepath.Join(sp.SpacePath, "no-write-dir")
	check(os.Mkdir(lockedDir, 0700))
	lockedFile := filepath.Join(lockedDir, "file.txt")
	check(os.WriteFile(lockedFile, []byte("protected"), 0600))
	defer func() { _ = os.Chmod(lockedDir, 0700) }()
	check(os.Chmod(lockedDir, 0500))
	probe := filepath.Join(lockedDir, "probe")
	if err := os.WriteFile(probe, nil, 0600); err == nil {
		check(os.Remove(probe))
	} else if errors.Is(err, os.ErrPermission) {
		if err := ftp.Delete("/Visible/no-write-dir/file.txt"); err == nil {
			t.Fatal("FTP DELETE succeeded despite failed filesystem move")
		}
		var records int
		check(db.QueryRow(`SELECT COUNT(*) FROM trash_items WHERE space_id = ? AND original_path = 'no-write-dir/file.txt'`, sp.ID).Scan(&records))
		if data, err := os.ReadFile(lockedFile); err != nil || string(data) != "protected" || records != 0 {
			t.Fatalf("failed move left source = %q (%v) and records = %d", data, err, records)
		}
	}
	_, err = db.Exec(`INSERT INTO trash_items (space_id, original_path, storage_path, item_name, is_dir, item_size, deleted_by, deleted_at)
		VALUES (?, 'interrupted.txt', '.cohesion_trash/absent', 'interrupted.txt', 0, 0, 'writer', CURRENT_TIMESTAMP)`, sp.ID)
	check(err)
	const badStorage = space.TrashDirectoryName + "/invalid-link"
	if err := os.Symlink(filepath.Join(sp.SpacePath, "seed.txt"), filepath.Join(sp.SpacePath, badStorage)); err == nil {
		_, err := db.Exec(`INSERT INTO trash_items (space_id, original_path, storage_path, item_name, is_dir, item_size, deleted_by, deleted_at)
			VALUES (?, 'invalid.txt', ?, 'invalid.txt', 0, 0, 'writer', CURRENT_TIMESTAMP)`, sp.ID, badStorage)
		check(err)
	}

	// A fresh server must find the same items in the existing trash store.
	api := fmt.Sprintf("%s/api/spaces/%d/files", restartHTTP().URL, sp.ID)
	list, err := browser.Get(api + "/trash")
	check(err)
	defer list.Body.Close()
	if list.StatusCode != http.StatusOK {
		t.Fatalf("trash list status %d", list.StatusCode)
	}
	var trash struct {
		Items []struct {
			ID           int64
			OriginalPath string
			ItemName     string
			DeletedBy    string
			IsDir        bool
			ItemSize     int64
		}
	}
	check(json.NewDecoder(list.Body).Decode(&trash))
	want := []struct {
		path  string
		isDir bool
		data  string
	}{
		{"ftpdir", true, ""}, {"ftpdir/moved.txt", false, "ftp"},
		{"sftpdir", true, ""}, {"sftpdir/moved.txt", false, "sf"},
		{"davdir", true, ""}, {"davdir/moved.txt", false, "dav"},
		{"dav-recursive", true, ""}, {"parallel.txt", false, "parallel"},
	}
	if len(trash.Items) != len(want) {
		t.Fatalf("trash items = %+v", trash.Items)
	}
	ids := make([]int64, 0, len(want))
	for _, entry := range want {
		if _, err := os.Stat(filepath.Join(sp.SpacePath, entry.path)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("original %s still accessible: %v", entry.path, err)
		}
		for _, item := range trash.Items {
			if item.OriginalPath == entry.path {
				if item.ItemName != filepath.Base(entry.path) || item.DeletedBy != "writer" || item.IsDir != entry.isDir || item.ItemSize != int64(len(entry.data)) {
					t.Errorf("incorrect trash metadata for %s: %+v", entry.path, item)
				}
				ids = append(ids, item.ID)
				break
			}
		}
	}
	if len(ids) != len(want) {
		t.Fatalf("missing trash items: %+v", trash.Items)
	}
	body, err := json.Marshal(map[string][]int64{"ids": ids})
	check(err)
	restore, err := browser.Post(api+"/trash-restore", "application/json", strings.NewReader(string(body)))
	check(err)
	defer restore.Body.Close()
	var restored struct{ Succeeded, Failed []json.RawMessage }
	check(json.NewDecoder(restore.Body).Decode(&restored))
	if restore.StatusCode != http.StatusOK || len(restored.Succeeded) != len(want) || len(restored.Failed) != 0 {
		t.Fatalf("restore status %d, succeeded %d, failures: %s", restore.StatusCode, len(restored.Succeeded), restored.Failed)
	}
	for _, entry := range want {
		fullPath := filepath.Join(sp.SpacePath, entry.path)
		if entry.isDir {
			info, err := os.Stat(fullPath)
			if err != nil || !info.IsDir() {
				t.Errorf("directory %s was not restored: %v", entry.path, err)
			}
		} else if data, err := os.ReadFile(fullPath); err != nil || string(data) != entry.data {
			t.Errorf("restored %s = %q, %v", entry.path, data, err)
		}
	}
	if data, err := os.ReadFile(filepath.Join(sp.SpacePath, "dav-recursive/deep/file.bin")); err != nil || string(data) != "\x00\x01\x02 webdav payload" {
		t.Errorf("restored recursive payload = %q, %v", data, err)
	}
}
