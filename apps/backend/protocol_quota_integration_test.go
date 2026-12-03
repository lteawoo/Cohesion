package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/textproto"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	ftpclient "github.com/jlaffaye/ftp"
	sftpclient "github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
	"taeu.kr/cohesion/internal/config"
	"taeu.kr/cohesion/internal/platform/database"
	"taeu.kr/cohesion/internal/protocolfs"
	"taeu.kr/cohesion/internal/space"
	spacehandler "taeu.kr/cohesion/internal/space/handler"
	spacestore "taeu.kr/cohesion/internal/space/store"
)

func TestProtocolClientsQuota(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	const username, password = "writer", "disposable-quota-password"
	keyPath := filepath.Join(dir, "hostkey")
	t.Setenv("COHESION_SFTP_HOST_KEY_FILE", keyPath)
	t.Setenv("COHESION_JWT_SECRET", "protocol-quota-test-secret-123456")
	t.Setenv("COHESION_ADMIN_USER", username)
	t.Setenv("COHESION_ADMIN_PASSWORD", password)
	t.Setenv("COHESION_ADMIN_NICKNAME", "Quota Admin")

	db, err := sql.Open("sqlite3", filepath.Join(dir, "test.db"))
	must(t, err)
	t.Cleanup(func() { db.Close() })
	db.SetMaxOpenConns(1)
	must(t, database.Migrate(ctx, db))
	spaces := space.NewService(spacestore.NewStore(db))

	newSpace := func(t *testing.T, name string, limit int64, files map[string]string) *space.Space {
		t.Helper()
		root := filepath.Join(dir, name)
		must(t, os.Mkdir(root, 0700))
		for name, contents := range files {
			file := filepath.Join(root, name)
			must(t, os.MkdirAll(filepath.Dir(file), 0700))
			must(t, os.WriteFile(file, []byte(contents), 0600))
		}
		sp, err := spaces.CreateSpace(ctx, &space.CreateSpaceRequest{SpaceName: name, SpacePath: root, QuotaBytes: &limit})
		must(t, err)
		return sp
	}

	recovered := newSpace(t, "Recovered", 4, nil)
	stagePath := filepath.Join(recovered.SpacePath, protocolfs.UploadStagePrefix+strings.Repeat("A", 32))
	must(t, os.Mkdir(stagePath, 0700))
	must(t, os.WriteFile(filepath.Join(stagePath, "payload"), []byte("new"), 0600))
	must(t, os.WriteFile(filepath.Join(stagePath, "previous"), []byte("old"), 0600))
	must(t, os.WriteFile(filepath.Join(stagePath, "target"), []byte("safe.txt"), 0600))
	must(t, spacestore.NewTransferStore(db).AddUploadStage(ctx, stagePath))
	transfers, err := spacehandler.NewTransferRuntime(ctx, db, spaces, filepath.Join(dir, "transfers"))
	must(t, err)
	assertProtocolFile(t, recovered.SpacePath, "safe.txt", "old")
	assertProtocolStagesClean(t, db, recovered.SpacePath)

	port := func() int {
		l, err := net.Listen("tcp4", "127.0.0.1:0")
		must(t, err)
		port := l.Addr().(*net.TCPAddr).Port
		must(t, l.Close())
		return port
	}
	ftpPort, sftpPort := port(), port()
	oldConfig := config.Conf
	t.Cleanup(func() { config.Conf = oldConfig })
	config.Conf.Server = config.Server{Port: "3000", WebdavEnabled: true, FtpEnabled: true, FtpPort: ftpPort, SftpEnabled: true, SftpPort: sftpPort}
	library := testLibraryIndex(t, db, spaces)
	server, ftpService, sftpService, audit, err := createServer(db, nil, nil, nil, spaces, transfers, library)
	must(t, err)
	t.Cleanup(func() { server.Shutdown(ctx); audit.Close(ctx) })
	must(t, ftpService.Start())
	t.Cleanup(func() { ftpService.Stop() })
	must(t, sftpService.Start())
	t.Cleanup(func() { sftpService.Stop() })
	httpServer := httptest.NewServer(server.Handler)
	t.Cleanup(httpServer.Close)
	jar, err := cookiejar.New(nil)
	must(t, err)
	client := &http.Client{Jar: jar, Timeout: 5 * time.Second}
	request := func(t *testing.T, method, path string, body io.Reader, headers map[string]string) (int, []byte) {
		t.Helper()
		req, err := http.NewRequest(method, httpServer.URL+path, body)
		must(t, err)
		if strings.HasPrefix(path, "/dav/") {
			req.SetBasicAuth(username, password)
		} else {
			req.Header.Set("Content-Type", "application/json")
		}
		for name, value := range headers {
			req.Header.Set(name, value)
		}
		res, err := client.Do(req)
		must(t, err)
		defer res.Body.Close()
		data, err := io.ReadAll(res.Body)
		must(t, err)
		return res.StatusCode, data
	}
	credentials := fmt.Sprintf(`{"username":%q,"password":%q}`, username, password)
	status, body := request(t, http.MethodPost, "/api/auth/login", strings.NewReader(credentials), nil)
	if status != http.StatusOK {
		t.Fatalf("browser login status=%d: %s", status, body)
	}

	key, err := os.ReadFile(keyPath)
	must(t, err)
	signer, err := ssh.ParsePrivateKey(key)
	must(t, err)
	dialSSH := func(t *testing.T) (*ssh.Client, *sftpclient.Client) {
		t.Helper()
		conn, err := ssh.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", sftpPort), &ssh.ClientConfig{
			User: username, Auth: []ssh.AuthMethod{ssh.Password(password)}, HostKeyCallback: ssh.FixedHostKey(signer.PublicKey()), Timeout: 3 * time.Second,
		})
		must(t, err)
		t.Cleanup(func() { conn.Close() })
		client, err := sftpclient.NewClient(conn)
		must(t, err)
		t.Cleanup(func() { client.Close() })
		return conn, client
	}
	beginSession := func(t *testing.T, sp *space.Space, size, want int) string {
		t.Helper()
		path := fmt.Sprintf("/api/spaces/%d/files/upload-sessions", sp.ID)
		status, body := request(t, http.MethodPost, path, strings.NewReader(fmt.Sprintf(`{"filename":"browser.txt","size":%d}`, size)), nil)
		if status != want {
			t.Fatalf("browser admission status=%d want=%d: %s", status, want, body)
		}
		if want != http.StatusOK {
			return ""
		}
		var session struct{ ID string }
		must(t, json.Unmarshal(body, &session))
		if session.ID == "" {
			t.Fatalf("missing upload ID: %s", body)
		}
		return path + "?id=" + session.ID
	}

	expectUsage := func(t *testing.T, sp *space.Space, files, trash, reserved, available int64) {
		t.Helper()
		status, body := request(t, http.MethodGet, "/api/spaces/usage", nil, nil)
		if status != http.StatusOK {
			t.Fatalf("usage status=%d: %s", status, body)
		}
		var items []struct {
			SpaceID, UsedBytes                                   int64
			FileBytes, TrashBytes, ReservedBytes, AvailableBytes *int64
		}
		must(t, json.Unmarshal(body, &items))
		for _, item := range items {
			if item.SpaceID == sp.ID && item.UsedBytes == files+trash &&
				item.FileBytes != nil && *item.FileBytes == files &&
				item.TrashBytes != nil && *item.TrashBytes == trash &&
				item.ReservedBytes != nil && *item.ReservedBytes == reserved &&
				item.AvailableBytes != nil && *item.AvailableBytes == available {
				return
			}
		}
		t.Fatalf("usage for %s: want files=%d, trash=%d, reserved=%d, available=%d; got %s",
			sp.SpaceName, files, trash, reserved, available, body)
	}

	t.Run("Browser publication and trash mutations update the usage breakdown", func(t *testing.T) {
		sp := newSpace(t, "Browser", 12, map[string]string{"dir/nested.txt": "seed"})
		expectUsage(t, sp, 4, 0, 0, 8)
		session := beginSession(t, sp, 5, http.StatusOK)
		expectUsage(t, sp, 4, 0, 5, 3)
		requireResponse := func(method, path string, data io.Reader, headers map[string]string) []byte {
			t.Helper()
			status, body := request(t, method, path, data, headers)
			if status != http.StatusOK {
				t.Fatalf("%s %s status=%d: %s", method, path, status, body)
			}
			return body
		}
		requireResponse(http.MethodPatch, session, strings.NewReader("hello"), map[string]string{"Upload-Offset": "0"})
		requireResponse(http.MethodPost, session, nil, nil)
		assertProtocolFile(t, sp.SpacePath, "browser.txt", "hello")
		expectUsage(t, sp, 9, 0, 0, 3)

		base := fmt.Sprintf("/api/spaces/%d/files/", sp.ID)
		deleted := requireResponse(http.MethodPost, base+"delete", strings.NewReader(`{"path":"dir"}`), nil)
		var item struct{ TrashItemID int64 }
		must(t, json.Unmarshal(deleted, &item))
		expectUsage(t, sp, 5, 4, 0, 3)
		requireResponse(http.MethodPost, base+"trash-restore", strings.NewReader(fmt.Sprintf(`{"ids":[%d]}`, item.TrashItemID)), nil)
		assertProtocolFile(t, sp.SpacePath, "dir/nested.txt", "seed")
		expectUsage(t, sp, 9, 0, 0, 3)
		requireResponse(http.MethodPost, base+"delete", strings.NewReader(`{"path":"dir"}`), nil)
		requireResponse(http.MethodPost, base+"trash-empty", strings.NewReader("{}"), nil)
		expectUsage(t, sp, 5, 0, 0, 7)
	})

	t.Run("FTP shares a browser reservation and preserves failed appends", func(t *testing.T) {
		sp := newSpace(t, "FTP", 12, map[string]string{"seed.txt": "seed"})
		session := beginSession(t, sp, 5, http.StatusOK)
		expectUsage(t, sp, 4, 0, 5, 3)
		defer func() {
			if session != "" {
				request(t, http.MethodDelete, session, nil, nil)
			}
		}()
		conn, err := ftpclient.Dial(fmt.Sprintf("127.0.0.1:%d", ftpPort), ftpclient.DialWithTimeout(3*time.Second))
		must(t, err)
		defer conn.Quit()
		must(t, conn.Login(username, password))
		must(t, conn.StorFrom("/FTP/seed.txt", strings.NewReader("AB"), 2))
		must(t, conn.Append("/FTP/seed.txt", strings.NewReader("xyz")))
		err = conn.Append("/FTP/seed.txt", strings.NewReader("!"))
		var ftpError *textproto.Error
		if !errors.As(err, &ftpError) || ftpError.Code != 552 {
			t.Fatalf("expected FTP storage error 552, got %v", err)
		}
		assertProtocolFile(t, sp.SpacePath, "seed.txt", "seABxyz")
		expectUsage(t, sp, 7, 0, 5, 0)
		status, body := request(t, http.MethodDelete, session, nil, nil)
		if status != http.StatusNoContent {
			t.Fatalf("cancel browser reservation status=%d: %s", status, body)
		}
		session = ""
		expectUsage(t, sp, 7, 0, 0, 5)
		must(t, conn.Append("/FTP/seed.txt", strings.NewReader("!")))
		assertProtocolFile(t, sp.SpacePath, "seed.txt", "seABxyz!")
		expectUsage(t, sp, 8, 0, 0, 4)
		assertProtocolStagesClean(t, db, sp.SpacePath)
	})
	t.Run("FTP data reset aborts the staged overwrite", func(t *testing.T) {
		sp := newSpace(t, "Visible", 12, map[string]string{"active.bin": "old"})
		control, data := beginActiveUpload(t, ftpPort, password)
		defer control.Close()
		defer data.Close()
		_, err := data.Write([]byte("unfinished"))
		must(t, err)
		awaitProtocolStage(t, sp.SpacePath)
		expectUsage(t, sp, 3, 0, 7, 2)
		must(t, data.(*net.TCPConn).SetLinger(0))
		must(t, data.Close())
		code, _, err := control.ReadResponse(0)
		must(t, err)
		if code < 400 {
			t.Fatalf("FTP reset reported success: %d", code)
		}
		assertProtocolFile(t, sp.SpacePath, "active.bin", "old")
		assertProtocolStagesClean(t, db, sp.SpacePath)
		expectUsage(t, sp, 3, 0, 0, 9)
	})

	t.Run("SFTP reserves sparse writes and discards failed or stale stages", func(t *testing.T) {
		sp := newSpace(t, "SFTP", 12, map[string]string{"seed.txt": "seed"})
		_, conn := dialSSH(t)
		file, err := conn.Create("/SFTP/sparse.txt")
		must(t, err)
		_, err = file.WriteAt([]byte("A"), 7)
		must(t, err)
		stat, err := file.Stat()
		must(t, err)
		if stat.Size() != 8 {
			t.Fatalf("sparse staged size=%d", stat.Size())
		}
		expectUsage(t, sp, 4, 0, 8, 0)
		beginSession(t, sp, 1, http.StatusInsufficientStorage)
		if err := file.Truncate(9); err == nil {
			t.Fatal("over-quota ftruncate succeeded")
		}
		if err := file.Close(); err == nil {
			t.Fatal("failed handle close succeeded")
		}
		assertMissingProtocolFile(t, sp.SpacePath, "sparse.txt")
		expectUsage(t, sp, 4, 0, 0, 8)

		file, err = conn.OpenFile("/SFTP/seed.txt", os.O_RDWR)
		must(t, err)
		must(t, file.Truncate(8))
		must(t, file.Truncate(3))
		must(t, file.Close())
		assertProtocolFile(t, sp.SpacePath, "seed.txt", "see")
		expectUsage(t, sp, 3, 0, 0, 9)
		first, err := conn.OpenFile("/SFTP/seed.txt", os.O_WRONLY|os.O_TRUNC)
		must(t, err)
		second, err := conn.OpenFile("/SFTP/seed.txt", os.O_WRONLY|os.O_TRUNC)
		must(t, err)
		_, err = first.Write([]byte("one"))
		must(t, err)
		_, err = second.Write([]byte("two"))
		must(t, err)
		must(t, first.Close())
		if err := second.Close(); err == nil {
			t.Fatal("stale writer replaced a newer file")
		}
		assertProtocolFile(t, sp.SpacePath, "seed.txt", "one")
		assertProtocolStagesClean(t, db, sp.SpacePath)
	})

	t.Run("SFTP staged data is excluded when a directory has alternate casing", func(t *testing.T) {
		sp := newSpace(t, "CaseUsage", 8, map[string]string{"Media/seed.txt": "seed"})
		if _, err := os.Stat(filepath.Join(sp.SpacePath, "media")); errors.Is(err, os.ErrNotExist) {
			t.Skip("case-sensitive filesystem")
		} else {
			must(t, err)
		}
		_, conn := dialSSH(t)
		file, err := conn.Create("/CaseUsage/media/incoming.txt")
		must(t, err)
		defer file.Close()
		_, err = file.Write([]byte("data"))
		must(t, err)
		path := fmt.Sprintf("/api/spaces/%d/quota", sp.ID)
		status, body := request(t, http.MethodPatch, path, strings.NewReader(`{"quotaBytes":8}`), nil)
		if status != http.StatusOK {
			t.Fatalf("quota refresh status=%d: %s", status, body)
		}
		expectUsage(t, sp, 4, 0, 4, 0)
		must(t, file.Close())
		assertProtocolFile(t, sp.SpacePath, "Media/incoming.txt", "data")
		expectUsage(t, sp, 8, 0, 0, 0)
	})

	t.Run("SFTP disconnect and live quota changes", func(t *testing.T) {
		sp := newSpace(t, "Disconnect", 12, map[string]string{"dir/old.txt": "old"})
		sshConn, conn := dialSSH(t)
		file, err := conn.OpenFile("/Disconnect/dir/old.txt", os.O_WRONLY|os.O_TRUNC)
		must(t, err)
		_, err = file.Write([]byte("uncommitted"))
		must(t, err)
		if err := conn.Rename("/Disconnect/dir", "/Disconnect/moved"); err == nil {
			t.Fatal("directory carrying an active write was moved")
		}
		must(t, sshConn.Close())
		assertProtocolStagesClean(t, db, sp.SpacePath)
		assertProtocolFile(t, sp.SpacePath, "dir/old.txt", "old")

		_, conn = dialSSH(t)
		_, err = spaces.UpdateSpaceQuota(ctx, sp.ID, nil)
		must(t, err)
		file, err = conn.OpenFile("/Disconnect/dir/old.txt", os.O_WRONLY|os.O_TRUNC)
		must(t, err)
		_, err = file.Write([]byte("unlimited"))
		must(t, err)
		limit := int64(4)
		_, err = spaces.UpdateSpaceQuota(ctx, sp.ID, &limit)
		must(t, err)
		if err := file.Close(); err == nil {
			t.Fatal("publication ignored the new quota")
		}
		assertProtocolFile(t, sp.SpacePath, "dir/old.txt", "old")
		assertProtocolStagesClean(t, db, sp.SpacePath)
	})

	t.Run("DAV stages unknown-length PUT and whole collection COPY", func(t *testing.T) {
		sp := newSpace(t, "DAV", 13, map[string]string{"src/a.txt": "1234", "src/b.txt": "567", "dst/old.txt": "old"})
		headers := map[string]string{"Destination": "/dav/DAV/dst", "Overwrite": "T"}
		status, body := request(t, "COPY", "/dav/DAV/src", nil, headers)
		if status != http.StatusInsufficientStorage {
			t.Fatalf("over-quota COPY status=%d: %s", status, body)
		}
		assertProtocolFile(t, sp.SpacePath, "dst/old.txt", "old")
		assertMissingProtocolFile(t, sp.SpacePath, "dst/a.txt")

		limit := int64(14)
		_, err := spaces.UpdateSpaceQuota(ctx, sp.ID, &limit)
		must(t, err)
		status, body = request(t, "COPY", "/dav/DAV/src", nil, headers)
		if status != http.StatusNoContent {
			t.Fatalf("exact quota COPY status=%d: %s", status, body)
		}
		assertProtocolFile(t, sp.SpacePath, "dst/a.txt", "1234")
		assertProtocolFile(t, sp.SpacePath, "dst/b.txt", "567")
		assertMissingProtocolFile(t, sp.SpacePath, "dst/old.txt")

		bodyReader := struct{ io.Reader }{strings.NewReader("12345")}
		status, body = request(t, http.MethodPut, "/dav/DAV/dst/a.txt", bodyReader, nil)
		if status != http.StatusInsufficientStorage {
			t.Fatalf("unknown-length PUT status=%d: %s", status, body)
		}
		assertProtocolFile(t, sp.SpacePath, "dst/a.txt", "1234")
		assertProtocolStagesClean(t, db, sp.SpacePath)

		put, write := io.Pipe()
		defer write.Close()
		req, err := http.NewRequest(http.MethodPut, httpServer.URL+"/dav/DAV/dst/a.txt", put)
		must(t, err)
		req.SetBasicAuth(username, password)
		done := make(chan error, 1)
		go func() {
			res, err := client.Do(req)
			if res != nil {
				res.Body.Close()
			}
			done <- err
		}()
		limit = 16
		_, err = spaces.UpdateSpaceQuota(ctx, sp.ID, &limit)
		must(t, err)
		_, err = write.Write([]byte("abcde"))
		must(t, err)
		awaitProtocolStage(t, filepath.Join(sp.SpacePath, "dst"))
		expectUsage(t, sp, 14, 0, 1, 1)
		must(t, write.CloseWithError(errors.New("test aborted PUT body")))
		if err := <-done; err == nil {
			t.Fatal("interrupted body completed successfully")
		}
		assertProtocolStagesClean(t, db, sp.SpacePath)
		assertProtocolFile(t, sp.SpacePath, "dst/a.txt", "1234")
		expectUsage(t, sp, 14, 0, 0, 2)
		status, body = request(t, http.MethodPut, "/dav/DAV/dst/a.txt", strings.NewReader("123456"), nil)
		if status != http.StatusCreated {
			t.Fatalf("PUT status=%d: %s", status, body)
		}
		expectUsage(t, sp, 16, 0, 0, 0)
	})

	t.Run("DAV COPY honors native directory creation permissions", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("POSIX directory mode fixture")
		}
		sp := newSpace(t, "Modes", 15, map[string]string{"src/child.txt": "data"})
		must(t, os.Chmod(sp.SpacePath, 0700|os.ModeSetgid))
		must(t, os.Chmod(filepath.Join(sp.SpacePath, "src"), 0777))
		reference := filepath.Join(sp.SpacePath, "native")
		must(t, os.Mkdir(reference, 0777))
		status, body := request(t, "COPY", "/dav/Modes/src", nil, map[string]string{
			"Destination": "/dav/Modes/copied",
			"Depth":       "0",
		})
		if status != http.StatusCreated {
			t.Fatalf("shallow COPY status=%d: %s", status, body)
		}
		want, err := os.Stat(reference)
		must(t, err)
		got, err := os.Stat(filepath.Join(sp.SpacePath, "copied"))
		must(t, err)
		if got.Mode() != want.Mode() {
			t.Fatalf("COPY mode=%v want native mkdir mode=%v", got.Mode(), want.Mode())
		}
		assertProtocolStagesClean(t, db, sp.SpacePath)
	})

	t.Run("Inherited ACL that prevents safe staging", func(t *testing.T) {
		if runtime.GOOS != "darwin" {
			t.Skip("Darwin ACL inheritance fixture")
		}
		sp := newSpace(t, "ACL", 30, map[string]string{"src/a.txt": "new", "restricted/old.txt": "old"})
		restricted := filepath.Join(sp.SpacePath, "restricted")
		chmod := func(args ...string) {
			t.Helper()
			output, err := exec.Command("/bin/chmod", append(args, restricted)...).CombinedOutput()
			if err != nil {
				t.Fatalf("chmod %v failed: %v %s", args, err, output)
			}
		}
		chmod("+a", "everyone deny delete,directory_inherit,limit_inherit,only_inherit")
		defer chmod("-N")
		status, body := request(t, "COPY", "/dav/ACL/src", nil, map[string]string{"Destination": "/dav/ACL/restricted/new"})
		if status != http.StatusForbidden {
			t.Fatalf("COPY on unsafe staging parent status=%d: %s", status, body)
		}
		status, body = request(t, http.MethodPut, "/dav/ACL/restricted/old.txt", strings.NewReader("changed"), nil)
		if status != http.StatusForbidden {
			t.Fatalf("PUT on unsafe staging parent status=%d: %s", status, body)
		}
		ftp, err := ftpclient.Dial(fmt.Sprintf("127.0.0.1:%d", ftpPort), ftpclient.DialWithTimeout(3*time.Second))
		must(t, err)
		defer ftp.Quit()
		must(t, ftp.Login(username, password))
		if err := ftp.Stor("/ACL/restricted/old.txt", strings.NewReader("changed")); err == nil {
			t.Fatal("FTP STOR succeeded on unsafe staging parent")
		}
		_, sftp := dialSSH(t)
		if f, err := sftp.OpenFile("/ACL/restricted/old.txt", os.O_WRONLY|os.O_TRUNC); err == nil {
			f.Close()
			t.Fatal("SFTP open succeeded on unsafe staging parent")
		}
		assertMissingProtocolFile(t, sp.SpacePath, "restricted/new")
		assertProtocolFile(t, sp.SpacePath, "restricted/old.txt", "old")
		assertProtocolStagesClean(t, db, sp.SpacePath)
		chmod("-N")
		chmod("+a", "everyone deny delete,file_inherit,limit_inherit,only_inherit")
		status, body = request(t, http.MethodPut, "/dav/ACL/restricted/new.txt", strings.NewReader("data"), nil)
		if status != http.StatusForbidden {
			t.Fatalf("PUT with unsafe template inheritance status=%d: %s", status, body)
		}
		assertMissingProtocolFile(t, sp.SpacePath, "restricted/new.txt")
		assertProtocolStagesClean(t, db, sp.SpacePath)
	})

	t.Run("Windows pending data ACL and destination inheritance", func(t *testing.T) {
		if runtime.GOOS != "windows" {
			t.Skip("Windows DACL fixture")
		}
		sp := newSpace(t, "NTFS", 25, map[string]string{"private.txt": "old", "src/a.txt": "data"})
		acl := func(path string, args ...string) string {
			t.Helper()
			output, err := exec.Command("icacls.exe", append([]string{path}, args...)...).CombinedOutput()
			if err != nil {
				t.Fatalf("icacls %s failed: %v %s", path, err, output)
			}
			return string(output)
		}
		identity, err := exec.Command("whoami.exe").Output()
		must(t, err)
		acl(sp.SpacePath, "/grant", "*S-1-1-0:(OI)(CI)(RX)")
		const everyoneACE = "Everyone:"
		if !strings.Contains(acl(sp.SpacePath), everyoneACE) {
			t.Fatal("test parent lacks public read access")
		}
		private := filepath.Join(sp.SpacePath, "private.txt")
		acl(private, "/inheritance:r", "/grant:r", strings.TrimSpace(string(identity))+":(F)")
		if strings.Contains(acl(private), everyoneACE) {
			t.Fatal("test original should have restricted access")
		}

		read, write := io.Pipe()
		defer write.Close()
		req, err := http.NewRequest(http.MethodPut, httpServer.URL+"/dav/NTFS/private.txt", read)
		must(t, err)
		req.SetBasicAuth(username, password)
		type result struct {
			status int
			err    error
		}
		done := make(chan result, 1)
		go func() {
			resp, err := client.Do(req)
			if err != nil {
				done <- result{err: err}
				return
			}
			resp.Body.Close()
			done <- result{status: resp.StatusCode}
		}()
		_, err = write.Write([]byte("new"))
		must(t, err)
		payload := awaitProtocolStage(t, sp.SpacePath)
		if stageACL := acl(payload); strings.Contains(stageACL, everyoneACE) {
			t.Fatalf("pending payload inherited public read access: %s", stageACL)
		}
		assertProtocolFile(t, sp.SpacePath, "private.txt", "old")
		must(t, write.Close())
		outcome := <-done
		must(t, outcome.err)
		if outcome.status != http.StatusCreated {
			t.Fatalf("staged PUT status=%d", outcome.status)
		}
		if observed := acl(private); strings.Contains(observed, everyoneACE) {
			t.Fatalf("existing destination became public: %s", observed)
		}
		assertProtocolFile(t, sp.SpacePath, "private.txt", "new")

		status, body := request(t, http.MethodPut, "/dav/NTFS/public.txt", strings.NewReader("public"), nil)
		if status != http.StatusCreated {
			t.Fatalf("new file PUT status=%d: %s", status, body)
		}
		status, body = request(t, "COPY", "/dav/NTFS/src", nil, map[string]string{"Destination": "/dav/NTFS/dst"})
		if status != http.StatusCreated {
			t.Fatalf("new collection COPY status=%d: %s", status, body)
		}
		for _, path := range []string{"public.txt", "dst", "dst/a.txt"} {
			if observed := acl(filepath.Join(sp.SpacePath, path)); !strings.Contains(observed, everyoneACE) {
				t.Fatalf("missing ordinary inherited access on %s: %s", path, observed)
			}
		}
		assertProtocolFile(t, sp.SpacePath, "dst/a.txt", "data")
		assertProtocolStagesClean(t, db, sp.SpacePath)
	})
	assertProtocolStagesClean(t, db, dir)
}

func awaitProtocolStage(t *testing.T, directory string) string {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		stages, err := filepath.Glob(filepath.Join(directory, protocolfs.UploadStagePrefix+"*", "payload"))
		must(t, err)
		for _, stage := range stages {
			if stat, err := os.Stat(stage); err == nil && stat.Size() > 0 {
				return stage
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("client did not write to a protocol stage")
	return ""
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func assertProtocolFile(t *testing.T, root, name, want string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, name))
	must(t, err)
	if string(data) != want {
		t.Fatalf("%s got %q want %q", name, data, want)
	}
}

func assertMissingProtocolFile(t *testing.T, root, name string) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(root, name)); !os.IsNotExist(err) {
		t.Fatalf("%s should not exist: %v", name, err)
	}
}

func assertProtocolStagesClean(t *testing.T, db *sql.DB, root string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		var journal []string
		rows, err := db.Query("SELECT path FROM upload_staging_files")
		must(t, err)
		for rows.Next() {
			var path string
			if err := rows.Scan(&path); err != nil {
				rows.Close()
				t.Fatal(err)
			}
			if relative, err := filepath.Rel(root, path); err == nil && filepath.IsLocal(relative) {
				journal = append(journal, path)
			}
		}
		must(t, errors.Join(rows.Err(), rows.Close()))
		var stages []string
		must(t, filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
			if err != nil {
				if path != root && errors.Is(err, os.ErrNotExist) {
					return nil
				}
				return err
			}
			if strings.HasPrefix(entry.Name(), protocolfs.UploadStagePrefix) {
				stages = append(stages, path)
				if entry.IsDir() {
					return filepath.SkipDir
				}
			}
			return nil
		}))
		if len(journal) == 0 && len(stages) == 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("stage cleanup left journal paths %v and disk paths %v", journal, stages)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
