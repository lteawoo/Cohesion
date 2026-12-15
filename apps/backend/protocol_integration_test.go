package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/textproto"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	ftpclient "github.com/jlaffaye/ftp"
	sftpclient "github.com/pkg/sftp"
	sshclient "golang.org/x/crypto/ssh"
	"taeu.kr/cohesion/internal/account"
	accountstore "taeu.kr/cohesion/internal/account/store"
	auditlog "taeu.kr/cohesion/internal/audit"
	"taeu.kr/cohesion/internal/config"
	ftpserver "taeu.kr/cohesion/internal/ftp"
	"taeu.kr/cohesion/internal/platform/database"
	"taeu.kr/cohesion/internal/sftp"
	"taeu.kr/cohesion/internal/space"
	spacehandler "taeu.kr/cohesion/internal/space/handler"
	spacestore "taeu.kr/cohesion/internal/space/store"
	"taeu.kr/cohesion/internal/webdav"
)

func TestProtocolClients(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("COHESION_SFTP_HOST_KEY_FILE", filepath.Join(dir, "hostkey"))
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	ctx := context.Background()
	db, err := sql.Open("sqlite3", filepath.Join(dir, "qa.db"))
	check(err)
	defer db.Close()
	check(database.Migrate(ctx, db))
	accounts := account.NewService(accountstore.NewStore(db))
	spaces := space.NewService(spacestore.NewStore(db))
	createSpace := func(name string) *space.Space {
		p := filepath.Join(dir, name)
		check(os.Mkdir(p, 0700))
		check(os.WriteFile(filepath.Join(p, "seed.txt"), []byte("seed"), 0600))
		obj, err := spaces.CreateSpace(ctx, &space.CreateSpaceRequest{SpaceName: name, SpacePath: p})
		check(err)
		return obj
	}
	visible := createSpace("Visible")
	createSpace("Hidden")
	const password = "test-password"
	for name, perm := range map[string]account.Permission{"reader": account.PermissionRead, "writer": account.PermissionWrite, "outsider": ""} {
		u, err := accounts.CreateUser(ctx, &account.CreateUserRequest{Username: name, Password: password, Nickname: name})
		check(err)
		if perm != "" {
			check(accounts.ReplaceUserPermissions(ctx, u.ID, []*account.UserSpacePermission{{UserID: u.ID, SpaceID: visible.ID, Permission: perm}}))
		}
	}
	_, err = accounts.CreateRole(ctx, "custom-reader", "Protocol test")
	check(err)
	check(accounts.ReplaceRolePermissions(ctx, "custom-reader", []string{"file.read"}))
	custom, err := accounts.CreateUser(ctx, &account.CreateUserRequest{Username: "restricted", Password: password, Nickname: "restricted", Role: "custom-reader"})
	check(err)
	check(accounts.ReplaceUserPermissions(ctx, custom.ID, []*account.UserSpacePermission{{UserID: custom.ID, SpaceID: visible.ID, Permission: account.PermissionWrite}}))
	port := func() int {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		check(err)
		p := l.Addr().(*net.TCPAddr).Port
		check(l.Close())
		return p
	}
	ftpPort, sftpPort := port(), port()
	t.Setenv("COHESION_JWT_SECRET", "protocol-integration-test-secret-123456")
	t.Setenv("COHESION_ADMIN_USER", "qaadmin")
	t.Setenv("COHESION_ADMIN_PASSWORD", "disposable-admin-password")
	t.Setenv("COHESION_ADMIN_NICKNAME", "QA Admin")
	conf := config.Conf
	defer func() { config.Conf = conf }()
	config.Conf.Server = config.Server{Port: "3000", WebdavEnabled: true, FtpEnabled: true, FtpPort: ftpPort, SftpEnabled: true, SftpPort: sftpPort}
	transfers, err := spacehandler.NewTransferRuntime(ctx, db, spaces, filepath.Join(dir, "transfers"))
	check(err)
	library := testLibraryIndex(t, db, spaces)
	srv, f, s, audit, err := createServer(db, nil, nil, nil, spaces, transfers, library)
	check(err)
	indexCtx, stopIndex := context.WithCancel(ctx)
	var workers sync.WaitGroup
	workers.Go(func() { library.Run(indexCtx) })
	defer func() { stopIndex(); workers.Wait() }()
	defer srv.Shutdown(ctx)
	defer audit.Close(ctx)
	check(f.Start())
	defer f.Stop()
	check(s.Start())
	defer s.Stop()
	h := httptest.NewServer(srv.Handler)
	defer h.Close()
	expect := func(t *testing.T, err error, want bool) {
		t.Helper()
		if (err == nil) != want {
			t.Errorf("success want %t, got %v", want, err)
		}
	}
	ftpDial := func() (*ftpclient.ServerConn, error) {
		return ftpclient.Dial(fmt.Sprintf("127.0.0.1:%d", ftpPort), ftpclient.DialWithTimeout(3*time.Second))
	}
	keyPEM, err := os.ReadFile(filepath.Join(dir, "hostkey"))
	check(err)
	signer, err := sshclient.ParsePrivateKey(keyPEM)
	check(err)
	sshDial := func(user, pass string) (*sshclient.Client, error) {
		return sshclient.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", sftpPort), &sshclient.ClientConfig{User: user, Auth: []sshclient.AuthMethod{sshclient.Password(pass)}, HostKeyCallback: sshclient.FixedHostKey(signer.PublicKey()), Timeout: 3 * time.Second})
	}
	req := func(t *testing.T, method, path, user, pass, body string, header map[string]string) (int, string, http.Header) {
		t.Helper()
		r, err := http.NewRequest(method, h.URL+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		if user != "" {
			r.SetBasicAuth(user, pass)
		}
		for k, v := range header {
			r.Header.Set(k, v)
		}
		res, err := h.Client().Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		data, err := io.ReadAll(res.Body)
		if err != nil {
			t.Fatal(err)
		}
		return res.StatusCode, string(data), res.Header
	}
	login, err := h.Client().Post(h.URL+"/api/auth/login", "application/json", strings.NewReader(`{"username":"writer","password":"test-password"}`))
	check(err)
	if login.StatusCode != 200 {
		t.Fatalf("login status %d", login.StatusCode)
	}
	jar, err := cookiejar.New(nil)
	check(err)
	jar.SetCookies(login.Request.URL, login.Cookies())
	login.Body.Close()
	browser := &http.Client{Jar: jar}
	search := func(query string) int {
		result, err := browser.Get(h.URL + "/api/search/files?q=" + query)
		check(err)
		defer result.Body.Close()
		if result.StatusCode != 200 {
			t.Fatalf("search status %d", result.StatusCode)
		}
		var response struct{ Items []struct{ Name string } }
		check(json.NewDecoder(result.Body).Decode(&response))
		return len(response.Items)
	}
	if seed := search("seed.txt"); seed != 1 {
		t.Fatalf("search control: %d", seed)
	}
	sample := func(name string) {
		info, err := os.Stat(filepath.Join(visible.SpacePath, name))
		check(err)
		if count := search(name); count != 1 || info.Size() == 0 {
			t.Errorf("%s size=%d indexed matches=%d", name, info.Size(), count)
		}
	}
	pinForReader := func(t *testing.T, path string) {
		t.Helper()
		if _, err := db.Exec("INSERT INTO library_favorites(user_id,space_id,path,is_dir,pinned_at) SELECT id,?,?,0,1 FROM users WHERE username='reader'", visible.ID, path); err != nil {
			t.Fatal(err)
		}
	}
	checkReaderPin := func(t *testing.T, path string, want bool) {
		t.Helper()
		var present bool
		if err := db.QueryRow("SELECT EXISTS(SELECT 1 FROM library_favorites f JOIN users u ON u.id=f.user_id WHERE u.username='reader' AND f.space_id=? AND f.path=?)", visible.ID, path).Scan(&present); err != nil || present != want {
			t.Fatalf("favorite %q: got %t, want %t (error %v)", path, present, want, err)
		}
	}
	for _, name := range []string{"reader", "writer", "outsider", "restricted"} {
		read, write := name != "outsider", name == "writer"
		t.Run("FTP/"+name, func(t *testing.T) {
			c, err := ftpDial()
			if err != nil {
				t.Fatal(err)
			}
			defer c.Quit()
			if err := c.Login(name, password); err != nil {
				t.Fatal(err)
			}
			paths, err := c.NameList("/")
			expect(t, err, true)
			if strings.Contains(strings.Join(paths, " "), "Visible") != read || strings.Contains(strings.Join(paths, " "), "Hidden") {
				t.Errorf("root paths %v", paths)
			}
			res, err := c.Retr("/Visible/seed.txt")
			expect(t, err, read)
			if res != nil {
				b, e := io.ReadAll(res)
				res.Close()
				if string(b) != "seed" || e != nil {
					t.Errorf("retrieve %q %v", b, e)
				}
			}
			res, err = c.Retr("/Hidden/seed.txt")
			expect(t, err, false)
			if res != nil {
				res.Close()
			}
			expect(t, c.Stor("/Visible/ftp.txt", strings.NewReader("ftp")), write)
			if !write {
				expect(t, c.Delete("/Visible/seed.txt"), false)
			}
			if write {
				if err := c.Rename("/Visible/ftp.txt", "/Visible/seed.txt"); err == nil {
					t.Fatal("FTP rename replaced an existing file")
				}
				sample("ftp.txt")
				if err := c.MakeDir("/Visible/ftp.txt"); err == nil {
					t.Fatal("MKD reported success for a file")
				}
				expect(t, c.MakeDir("/Visible/ftpdir"), true)
				pinForReader(t, "ftp.txt")
				expect(t, c.Rename("/Visible/ftp.txt", "/Visible/ftpdir/moved.txt"), true)
				checkReaderPin(t, "ftpdir/moved.txt", true)
				expect(t, c.Delete("/Visible/ftpdir"), false)
				expect(t, c.RemoveDir("/Visible/ftpdir"), false)
				expect(t, c.RemoveDir("/Visible/ftpdir/moved.txt"), false)
				expect(t, c.Delete("/Visible/ftpdir/moved.txt"), true)
				checkReaderPin(t, "ftpdir/moved.txt", false)
				expect(t, c.RemoveDir("/Visible/ftpdir"), true)
			}
		})
		t.Run("SFTP/"+name, func(t *testing.T) {
			ssh, err := sshDial(name, password)
			if err != nil {
				t.Fatal(err)
			}
			defer ssh.Close()
			c, err := sftpclient.NewClient(ssh)
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			paths, err := c.ReadDir("/")
			expect(t, err, true)
			found := false
			for _, p := range paths {
				if p.Name() == "Visible" {
					found = true
				}
				if p.Name() == "Hidden" {
					t.Error("hidden listed")
				}
			}
			if found != read {
				t.Errorf("visible listed: %t", found)
			}
			res, err := c.Open("/Visible/seed.txt")
			expect(t, err, read)
			if res != nil {
				b, e := io.ReadAll(res)
				res.Close()
				if string(b) != "seed" || e != nil {
					t.Errorf("retrieve %q %v", b, e)
				}
			}
			res, err = c.Open("/Hidden/seed.txt")
			expect(t, err, false)
			if res != nil {
				res.Close()
			}
			out, err := c.Create("/Visible/sftp.txt")
			expect(t, err, write)
			if out != nil {
				_, err = out.Write([]byte("sftp"))
				expect(t, err, true)
				expect(t, out.Close(), true)
			}
			if !write {
				expect(t, c.Remove("/Visible/seed.txt"), false)
			}
			if write {
				if err := c.Rename("/Visible/sftp.txt", "/Visible/seed.txt"); err == nil {
					t.Fatal("regular SFTP rename replaced an existing file")
				}
				sample("sftp.txt")
				appended, err := c.OpenFile("/Visible/sftp.txt", os.O_WRONLY|os.O_APPEND)
				check(err)
				_, err = appended.Write([]byte("!"))
				check(err)
				check(appended.Close())
				content, err := os.ReadFile(filepath.Join(visible.SpacePath, "sftp.txt"))
				check(err)
				if string(content) != "sftp!" {
					t.Fatalf("appended content = %q", content)
				}
				err = c.Truncate("/Visible/sftp.txt", 2)
				sizeInfo, statErr := c.Stat("/Visible/sftp.txt")
				check(statErr)
				if err != nil || sizeInfo.Size() != 2 {
					t.Fatalf("truncate: size=%d err=%v", sizeInfo.Size(), err)
				}
				if content, err := os.ReadFile(filepath.Join(visible.SpacePath, "sftp.txt")); err != nil || string(content) != "sf" {
					t.Fatalf("after truncate: %q %v", content, err)
				}
				expect(t, c.Mkdir("/Visible/sftpdir"), true)
				pinForReader(t, "sftp.txt")
				expect(t, c.Rename("/Visible/sftp.txt", "/Visible/sftpdir/moved.txt"), true)
				checkReaderPin(t, "sftpdir/moved.txt", true)
				expect(t, c.Remove("/Visible/sftpdir"), false)
				expect(t, c.RemoveDirectory("/Visible/sftpdir"), false)
				expect(t, c.RemoveDirectory("/Visible/sftpdir/moved.txt"), false)
				expect(t, c.Remove("/Visible/sftpdir/moved.txt"), true)
				checkReaderPin(t, "sftpdir/moved.txt", false)
				expect(t, c.RemoveDirectory("/Visible/sftpdir"), true)
				if _, err = c.Stat("/Visible/seed.txt"); err != nil {
					t.Fatal(err)
				}
			}
		})
		t.Run("WebDAV/"+name, func(t *testing.T) {
			code, body, _ := req(t, "PROPFIND", "/dav", name, password, "", map[string]string{"Depth": "1"})
			if code != 207 || strings.Contains(body, "Visible") != read || strings.Contains(body, "Hidden") {
				t.Errorf("PROPFIND %d %s", code, body)
			}
			code, body, _ = req(t, "GET", "/dav/Visible/seed.txt", name, password, "", nil)
			if read && (code != 200 || body != "seed") || !read && code != 403 {
				t.Errorf("GET %d %q", code, body)
			}
			code, _, _ = req(t, "GET", "/dav/Hidden/seed.txt", name, password, "", nil)
			if code != 403 {
				t.Errorf("hidden GET %d", code)
			}
			code, _, _ = req(t, "PUT", "/dav/Visible/dav.txt", name, password, "dav", nil)
			if write && code != 201 || !write && code != 403 {
				t.Errorf("PUT %d", code)
			}
			if !write {
				if code, _, _ := req(t, "DELETE", "/dav/Visible/seed.txt", name, password, "", nil); code != 403 {
					t.Errorf("DELETE without write access returned %d", code)
				}
			}
			if write {
				sample("dav.txt")
				for _, tc := range []struct {
					m, p   string
					hdr    map[string]string
					status int
				}{
					{"MKCOL", "/dav/Visible/davdir", nil, 201},
					{"MOVE", "/dav/Visible/dav.txt", map[string]string{"Destination": h.URL + "/dav/Visible/davdir/moved.txt"}, 201},
					{"DELETE", "/dav/Visible/davdir/moved.txt", nil, 204},
					{"DELETE", "/dav/Visible/davdir", nil, 204},
				} {
					code, _, _ := req(t, tc.m, tc.p, name, password, "", tc.hdr)
					if code != tc.status {
						t.Errorf("%s %d want %d", tc.m, code, tc.status)
					}
				}
			}
		})
	}
	t.Run("WebDAV_replaced_space", func(t *testing.T) {
		original := createSpace("Temporary")
		dav := webdav.NewService(spaces, accounts)
		stale, err := dav.GetWebDAVHandler(ctx, "Temporary")
		if err != nil {
			t.Fatal(err)
		}
		if err := spaces.DeleteSpace(ctx, original.ID); err != nil {
			t.Fatal(err)
		}
		replacement, err := spaces.CreateSpace(ctx, &space.CreateSpaceRequest{SpaceName: "Temporary", SpacePath: original.SpacePath})
		if err != nil {
			t.Fatal(err)
		}
		defer spaces.DeleteSpace(ctx, replacement.ID)
		put := func(h http.Handler) int {
			r := httptest.NewRequest("PUT", "/dav/Temporary/seed.txt", strings.NewReader("update"))
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r.WithContext(webdav.WithUsername(ctx, "qaadmin")))
			return w.Code
		}
		if code := put(stale); code < 400 {
			t.Errorf("stale handler PUT = %d", code)
		}
		current, err := dav.GetWebDAVHandler(ctx, "Temporary")
		if err != nil {
			t.Fatal(err)
		}
		if code := put(current); code != 201 {
			t.Errorf("current handler PUT = %d", code)
		}
	})
	t.Run("WebDAV_lock_across_rename", func(t *testing.T) {
		const info = `<lockinfo xmlns="DAV:"><lockscope><exclusive/></lockscope><locktype><write/></locktype></lockinfo>`
		const old = "/dav/Visible/seed.txt"
		code, body, headers := req(t, "LOCK", old, "writer", password, info, nil)
		token := headers.Get("Lock-Token")
		if code != 200 || token == "" {
			t.Fatalf("LOCK %d %s", code, body)
		}
		rename := func(name string) {
			t.Helper()
			if _, err := spaces.UpdateSpace(ctx, visible.ID, &space.UpdateSpaceRequest{SpaceName: &name}); err != nil {
				t.Fatal(err)
			}
		}
		rename("Changed")
		defer rename("Visible")
		const path = "/dav/Changed/seed.txt"
		if code, _, _ := req(t, "PUT", path, "writer", password, "seed", nil); code != 423 {
			t.Errorf("unconditional PUT after rename = %d", code)
		}
		hdr := map[string]string{"If": "(" + token + ")"}
		if code, body, _ := req(t, "LOCK", path, "writer", password, "", hdr); code != 200 || !strings.Contains(body, "/Changed/seed.txt") {
			t.Errorf("refresh %d %s", code, body)
		}
		if code, _, _ := req(t, "PUT", path, "writer", password, "seed", hdr); code != 201 {
			t.Errorf("conditional PUT after rename = %d", code)
		}
		if code, _, _ := req(t, "UNLOCK", path, "writer", password, "", map[string]string{"Lock-Token": token}); code != 204 {
			t.Errorf("UNLOCK = %d", code)
		}
	})
	t.Run("WebDAV_overwrite_retry", func(t *testing.T) {
		for name, body := range map[string]string{"move-src": "new", "move-dst": "existing"} {
			code, _, _ := req(t, "PUT", "/dav/Visible/"+name, "writer", password, body, nil)
			if code != 201 {
				t.Fatalf("PUT %s: %d", name, code)
			}
		}
		pinForReader(t, "move-src")
		headers := map[string]string{"Destination": h.URL + "/dav/Visible/move-dst", "Overwrite": "T"}
		code, _, _ := req(t, "MOVE", "/dav/Visible/move-src", "writer", password, "", headers)
		if code != 204 {
			t.Fatalf("overwrite status %d", code)
		}
		code, _, _ = req(t, "MOVE", "/dav/Visible/move-src", "writer", password, "", headers)
		if code < 400 {
			t.Fatalf("retry status %d", code)
		}
		checkReaderPin(t, "move-dst", true)
		checkReaderPin(t, "move-src", false)
		code, body, _ := req(t, "GET", "/dav/Visible/move-dst", "writer", password, "", nil)
		if code != 200 || body != "new" {
			t.Fatalf("destination after retry: %d %q", code, body)
		}
	})
	t.Run("WebDAV_case_only_rename", func(t *testing.T) {
		if code, _, _ := req(t, "PUT", "/dav/Visible/Report", "writer", password, "file bytes", nil); code != 201 {
			t.Fatalf("PUT returned %d", code)
		}
		pinForReader(t, "Report")
		source := "Report"
		if _, err := os.Stat(filepath.Join(visible.SpacePath, "REPORT")); err == nil {
			source = "REPORT"
		}
		hdr := map[string]string{"Destination": h.URL + "/dav/Visible/report", "Overwrite": "T"}
		code, _, _ := req(t, "MOVE", "/dav/Visible/"+source, "writer", password, "", hdr)
		if code != 201 && code != 204 {
			t.Fatalf("case-only MOVE status %d", code)
		}
		checkReaderPin(t, "report", true)
		checkReaderPin(t, "Report", false)
		code, body, _ := req(t, "GET", "/dav/Visible/report", "writer", password, "", nil)
		if code != 200 || body != "file bytes" {
			t.Fatalf("case-only destination %d %q", code, body)
		}
		entries, err := os.ReadDir(visible.SpacePath)
		if err != nil {
			t.Fatal(err)
		}
		for _, entry := range entries {
			if entry.Name() == "Report" {
				t.Fatal("old spelling still exists")
			}
		}
	})
	t.Run("WebDAV_copy", func(t *testing.T) {
		headers := map[string]string{"Destination": h.URL + "/dav/Visible/copied.txt"}
		if code, _, _ := req(t, "COPY", "/dav/Visible/seed.txt", "writer", password, "", headers); code != 201 {
			t.Fatalf("COPY returned %d", code)
		}
		if code, body, _ := req(t, "GET", "/dav/Visible/copied.txt", "writer", password, "", nil); code != 200 || body != "seed" {
			t.Fatalf("copied destination: %d %q", code, body)
		}
	})
	t.Run("WebDAV_replace_nonempty_collection", func(t *testing.T) {
		for name, child := range map[string]string{"collection-src": "new", "collection-dst": "old"} {
			base := "/dav/Visible/" + name
			if code, _, _ := req(t, "MKCOL", base, "writer", password, "", nil); code != 201 {
				t.Fatalf("MKCOL %s returned %d", name, code)
			}
			if code, _, _ := req(t, "PUT", base+"/"+child, "writer", password, child, nil); code != 201 {
				t.Fatalf("PUT %s returned %d", name, code)
			}
		}
		headers := map[string]string{"Destination": h.URL + "/dav/Visible/collection-dst", "Overwrite": "T"}
		code, _, _ := req(t, "MOVE", "/dav/Visible/collection-src", "writer", password, "", headers)
		if code != 204 {
			t.Fatalf("collection overwrite status %d", code)
		}
		code, body, _ := req(t, "GET", "/dav/Visible/collection-dst/new", "writer", password, "", nil)
		if code != 200 || body != "new" {
			t.Fatalf("new collection child: %d %q", code, body)
		}
		code, _, _ = req(t, "GET", "/dav/Visible/collection-dst/old", "writer", password, "", nil)
		if code != 404 {
			t.Fatalf("previous child status %d", code)
		}
	})
	for _, name := range []string{"ftp.txt", "sftp.txt", "dav.txt", "moved.txt"} {
		if n := search(name); n != 0 {
			t.Fatalf("deleted %q is still indexed (%d)", name, n)
		}
	}
	t.Run("trash", func(t *testing.T) {
		testProtocolTrash(t, db, visible, password, ftpDial, sshDial, req, h.URL, browser, func() *httptest.Server {
			fresh, _, _, freshAudit, err := createServer(db, nil, nil, nil, spaces, transfers, library)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = freshAudit.Close(ctx) })
			restarted := httptest.NewServer(fresh.Handler)
			t.Cleanup(restarted.Close)
			return restarted
		})
	})
	t.Run("authentication_and_discovery", func(t *testing.T) {
		c, err := ftpDial()
		if err != nil {
			t.Fatal(err)
		}
		defer c.Quit()
		expect(t, c.Login("reader", "bad-password"), false)
		ssh, err := sshDial("reader", "bad-password")
		expect(t, err, false)
		if ssh != nil {
			ssh.Close()
		}
		for _, path := range []string{"/dav", "/dav/"} {
			code, _, header := req(t, "OPTIONS", path, "", "", "", nil)
			if code != 200 || header.Get("DAV") == "" {
				t.Errorf("OPTIONS %s %d %v", path, code, header)
			}
		}
		for _, args := range [][4]string{{"OPTIONS", "/dav/Visible", "", ""}, {"PROPFIND", "/dav", "", ""}, {"GET", "/dav/Visible/seed.txt", "reader", "bad-password"}} {
			code, _, header := req(t, args[0], args[1], args[2], args[3], "", nil)
			if code != 401 || header.Get("WWW-Authenticate") == "" {
				t.Errorf("%s %s %d %v", args[0], args[1], code, header)
			}
		}
	})
	t.Run("configured_disabled", func(t *testing.T) {
		ftpOff, sftpOff := port(), port()
		config.Conf.Server = config.Server{Port: "3000", FtpPort: ftpOff, SftpPort: sftpOff}
		off, fo, so, audit, err := createServer(db, nil, nil, nil, spaces, transfers, library)
		if err != nil {
			t.Fatal(err)
		}
		defer off.Shutdown(ctx)
		defer audit.Close(ctx)
		expect(t, fo.Start(), true)
		defer fo.Stop()
		expect(t, so.Start(), true)
		defer so.Stop()
		for _, p := range []int{ftpOff, sftpOff} {
			c, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", p), time.Second)
			expect(t, err, false)
			if c != nil {
				c.Close()
			}
		}
		for _, path := range []string{"/dav", "/dav/"} {
			w := httptest.NewRecorder()
			off.Handler.ServeHTTP(w, httptest.NewRequest("OPTIONS", path, nil))
			if w.Code != 404 || w.Header().Get("DAV") != "" {
				t.Errorf("disabled DAV %s %d %v", path, w.Code, w.Header())
			}
		}
	})

	t.Run("FTP_binary_modes", func(t *testing.T) {
		verifyFTPTransfers(t, ftpPort, password)
	})
	t.Run("listener_lifecycle", func(t *testing.T) {
		expect(t, ftpserver.NewService(spaces, accounts, true, ftpPort).Start(), false)
		expect(t, sftp.NewService(spaces, accounts, true, sftpPort).Start(), false)
		expect(t, f.Start(), true)
		expect(t, s.Start(), true)
		activeControl, data := beginActiveUpload(t, ftpPort, password)
		defer activeControl.Close()
		defer data.Close()
		sshConn, err := sshDial("writer", password)
		check(err)
		defer sshConn.Close()
		hold, err := sftpclient.NewClient(sshConn)
		check(err)
		defer hold.Close()
		expect(t, f.Stop(), true)
		expect(t, s.Stop(), true)
		_ = data.SetReadDeadline(time.Now().Add(time.Second))
		if _, err := data.Read(make([]byte, 1)); err == nil {
			t.Fatal("FTP upload connection still open")
		} else if e, ok := err.(net.Error); ok && e.Timeout() {
			t.Fatal("FTP upload connection did not close")
		}
		if _, err := hold.Stat("/Visible/seed.txt"); err == nil {
			t.Fatal("SFTP connection still open")
		}
		if _, err := activeControl.Cmd("NOOP"); err == nil {
			if _, _, err = activeControl.ReadResponse(200); err == nil {
				t.Fatal("FTP control connection still open")
			}
		}
		for _, p := range []int{ftpPort, sftpPort} {
			c, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", p), time.Second)
			expect(t, err, false)
			if c != nil {
				c.Close()
			}
		}
		expect(t, f.Start(), true)
		expect(t, s.Start(), true)
		if c, err := ftpDial(); err != nil {
			t.Error(err)
		} else {
			c.Quit()
		}
		if c, err := sshDial("reader", password); err != nil {
			t.Error(err)
		} else {
			c.Close()
		}
	})
	t.Run("audit", func(t *testing.T) {
		check(audit.Close(ctx))
		type eventKey struct {
			protocol, action, actor, path, destination string
			result                                     auditlog.Result
		}
		seen := make(map[eventKey]bool)
		check(audit.Export(ctx, auditlog.ListFilter{}, func(event *auditlog.Log) error {
			protocol, _ := event.Metadata["protocol"].(string)
			if protocol == "" {
				return nil
			}
			encoded, err := json.Marshal(event)
			if err != nil {
				return err
			}
			if strings.Contains(string(encoded), password) || strings.Contains(string(encoded), "bad-password") {
				t.Error("a password was persisted in a protocol audit event")
			}
			path, _ := event.Metadata["path"].(string)
			destination, _ := event.Metadata["destinationPath"].(string)
			if event.Action == "protocol.auth" {
				if event.Target != protocol || event.SpaceID != nil {
					t.Errorf("unexpected authentication audit event: %+v", event)
				}
			} else if path != event.Target || event.SpaceID == nil {
				t.Errorf("file audit event lacks a relative path or space: %+v", event)
			}
			if event.SpaceID != nil && *event.SpaceID == visible.ID || event.Action == "protocol.auth" {
				seen[eventKey{protocol, event.Action, event.Actor, path, destination, event.Result}] = true
			}
			return nil
		}))
		for protocol, prefix := range map[string]string{"ftp": "ftp", "sftp": "sftp", "webdav": "dav"} {
			for _, expected := range []eventKey{
				{protocol, "protocol.auth", "writer", "", "", auditlog.ResultSuccess},
				{protocol, "protocol.auth", "reader", "", "", auditlog.ResultFailure},
				{protocol, "file.upload", "writer", prefix + ".txt", "", auditlog.ResultSuccess},
				{protocol, "file.mkdir", "writer", prefix + "dir", "", auditlog.ResultSuccess},
				{protocol, "file.move", "writer", prefix + ".txt", prefix + "dir/moved.txt", auditlog.ResultSuccess},
				{protocol, "file.trash", "writer", prefix + "dir/moved.txt", "", auditlog.ResultSuccess},
				{protocol, "file.access", "outsider", "seed.txt", "", auditlog.ResultDenied},
			} {
				if !seen[expected] {
					t.Errorf("missing protocol audit event %+v", expected)
				}
			}
		}
		for _, expected := range []eventKey{
			{"webdav", "protocol.auth", "unknown", "", "", auditlog.ResultDenied},
			{"webdav", "file.copy", "writer", "copied.txt", "", auditlog.ResultSuccess},
		} {
			if !seen[expected] {
				t.Errorf("missing protocol audit event %+v", expected)
			}
		}
	})
}

func verifyFTPTransfers(t *testing.T, port int, password string) {
	t.Helper()
	payload := []byte{0, 13, 10, 255, 1, 2, 3}
	for _, usePASV := range []bool{false, true} {
		opts := []ftpclient.DialOption{ftpclient.DialWithTimeout(3 * time.Second), ftpclient.DialWithDisabledEPSV(usePASV)}
		c, err := ftpclient.Dial(fmt.Sprintf("127.0.0.1:%d", port), opts...)
		if err != nil {
			t.Fatal(err)
		}
		if err := c.Login("writer", password); err != nil {
			t.Fatal(err)
		}
		name := "/Visible/passive.bin"
		if err := c.Stor(name, bytes.NewReader(payload)); err != nil {
			t.Fatal(err)
		}
		received, err := c.Retr(name)
		if err != nil {
			t.Fatal(err)
		}
		got, err := io.ReadAll(received)
		if err != nil {
			t.Fatal(err)
		}
		if err := received.Close(); err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, payload) {
			t.Fatalf("binary bytes %x", got)
		}
		if err := c.Delete(name); err != nil {
			t.Fatal(err)
		}
		if err := c.Quit(); err != nil {
			t.Fatal(err)
		}
	}
	control, data := beginActiveUpload(t, port, password)
	defer control.Close()
	if _, err := data.Write(payload); err != nil {
		t.Fatal(err)
	}
	data.Close()
	if _, _, err := control.ReadResponse(226); err != nil {
		t.Fatal(err)
	}
	// A client switches its next active-mode transfer to the legacy IPv4 address format.
	legacy, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.ParseIP("127.0.0.1")})
	if err != nil {
		t.Fatal(err)
	}
	defer legacy.Close()
	portLegacy := legacy.Addr().(*net.TCPAddr).Port
	if _, err := control.Cmd("LPRT 4,4,127,0,0,1,2,%d,%d", portLegacy/256, portLegacy%256); err != nil {
		t.Fatal(err)
	}
	if _, _, err := control.ReadResponse(200); err != nil {
		t.Fatal(err)
	}
	received, err := control.startTransfer(legacy, "RETR")
	if err != nil {
		t.Fatal(err)
	}
	defer received.Close()
	back, err := io.ReadAll(received)
	if err != nil || !bytes.Equal(back, payload) {
		t.Fatalf("LPRT data %x %v", back, err)
	}
	if _, _, err := control.ReadResponse(226); err != nil {
		t.Fatal(err)
	}
	t.Logf("LPRT download bytes=%x", back)
}

type activeFTPControl struct {
	*textproto.Conn
	raw      net.Conn
	deadline time.Time
}

// ftpserverlib connects to the listening socket before sending 150. Read the
// control reply first so a refused transfer isn't reported as an Accept timeout.
func (c activeFTPControl) startTransfer(listener *net.TCPListener, verb string) (net.Conn, error) {
	start := time.Now()
	deadline := start.Add(3 * time.Second)
	if c.deadline.Before(deadline) {
		deadline = c.deadline
	}
	if err := c.raw.SetReadDeadline(deadline); err != nil {
		return nil, err
	}
	defer c.raw.SetReadDeadline(c.deadline)
	if err := listener.SetDeadline(deadline); err != nil {
		return nil, err
	}
	if _, err := c.Cmd("%s /Visible/active.bin", verb); err != nil {
		return nil, fmt.Errorf("FTP %s send: %w", verb, err)
	}
	code, _, err := c.ReadResponse(0)
	if err != nil {
		return nil, fmt.Errorf("FTP %s control after %s: %w", verb, time.Since(start), err)
	}
	if code != 150 {
		return nil, fmt.Errorf("FTP %s control after %s: expected 150, received %d", verb, time.Since(start), code)
	}
	data, err := listener.Accept()
	if err != nil {
		return nil, fmt.Errorf("FTP %s data after 150 (%s): %w", verb, time.Since(start), err)
	}
	return data, nil
}

func TestFTPTransferRejection(t *testing.T) {
	client, server := net.Pipe()
	defer client.Close()
	defer server.Close()
	control := activeFTPControl{textproto.NewConn(client), client, time.Now().Add(15 * time.Second)}
	listener, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.ParseIP("127.0.0.1")})
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	go func() {
		conn := textproto.NewConn(server)
		defer conn.Close()
		if _, err := conn.ReadLine(); err == nil {
			conn.PrintfLine("425 unavailable")
		}
	}()
	if _, err := control.startTransfer(listener, "STOR"); err == nil || !strings.Contains(err.Error(), "received 425") {
		t.Fatalf("missing FTP refusal code: %v", err)
	}
}

func beginActiveUpload(t *testing.T, port int, password string) (activeFTPControl, net.Conn) {
	t.Helper()
	raw, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), 3*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(15 * time.Second)
	raw.SetDeadline(deadline)
	t.Cleanup(func() { raw.Close() })
	control := activeFTPControl{textproto.NewConn(raw), raw, deadline}
	if _, _, err := control.ReadResponse(220); err != nil {
		t.Fatal(err)
	}
	command := func(expect int, line string, args ...any) string {
		t.Helper()
		if _, err := control.Cmd(line, args...); err != nil {
			t.Fatal(err)
		}
		code, msg, err := control.ReadResponse(expect)
		if err != nil {
			t.Fatalf("FTP %s expected %d, received %d", strings.Fields(line)[0], expect, code)
		}
		return msg
	}
	command(331, "USER writer")
	command(230, "PASS %s", password)
	features := command(211, "FEAT")
	t.Logf("FTP FEAT %q", features)
	if !strings.Contains(features, "UTF8") || !strings.Contains(features, "EPSV") || !strings.Contains(features, "LPRT") {
		t.Fatalf("features %s", features)
	}
	command(200, "TYPE I")
	listener, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.ParseIP("127.0.0.1")})
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	p := listener.Addr().(*net.TCPAddr).Port
	command(200, "PORT 127,0,0,1,%d,%d", p/256, p%256)
	data, err := control.startTransfer(listener, "STOR")
	if err != nil {
		t.Fatal(err)
	}
	return control, data
}
