package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"runtime/pprof"
	"strings"
	"testing"
	"time"

	"taeu.kr/cohesion/internal/config"
	"taeu.kr/cohesion/internal/platform/database"
	"taeu.kr/cohesion/internal/space"
	spacehandler "taeu.kr/cohesion/internal/space/handler"
	spacestore "taeu.kr/cohesion/internal/space/store"
)

func TestMemorySoak(t *testing.T) {
	out := os.Getenv("COHESION_SOAK_OUTPUT")
	if out == "" {
		t.Skip("set COHESION_SOAK_OUTPUT to a new profile directory")
	}
	must(t, os.Mkdir(out, 0700))
	original := config.Conf
	oldRate := runtime.MemProfileRate
	defer func() { config.Conf = original; runtime.MemProfileRate = oldRate }()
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

	transfers, err := spacehandler.NewTransferRuntime(ctx, db, spaces, filepath.Join(dir, "transfers"))
	must(t, err)
	config.Conf.Server = config.Server{WebdavEnabled: true}
	library := testLibraryIndex(t, db, spaces)
	server, _, _, audit, err := createServer(db, nil, nil, nil, spaces, transfers, library)
	must(t, err)
	t.Cleanup(func() { server.Shutdown(ctx); audit.Close(ctx) })
	httpServer := httptest.NewServer(server.Handler)
	t.Cleanup(httpServer.Close)
	if os.Getenv("COHESION_SOAK_INDEX") == "1" {
		library.SetFavoriteWriteLock(spaces.LockWrites)
		indexCtx, stop := context.WithCancel(ctx)
		done := make(chan struct{})
		go func() {
			defer close(done)
			library.Run(indexCtx)
		}()
		t.Cleanup(func() { stop(); <-done })
	}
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
	check := func(method, url, data string) []byte {
		t.Helper()
		code, body := request(t, method, url, strings.NewReader(data), nil)
		if code < 200 || code >= 300 {
			t.Fatalf("%s %s status %d: %.300s", method, url, code, body)
		}
		return body
	}
	root := filepath.Join(dir, "share")
	must(t, os.Mkdir(root, 0700))
	runtime.MemProfileRate = 16384
	check("GET", "/api/health", "")
	start := time.Now()
	loops := 1000
	if testing.Short() {
		loops = 2
	}
	for i := 1; i <= loops; i++ {
		if i%100 == 0 {
			check("POST", "/api/auth/login", credentials)
		}
		for j := 0; j < 10; j++ {
			name := fmt.Sprintf("S%05d", 10*i+j)
			sp, err := spaces.CreateSpace(ctx, &space.CreateSpaceRequest{SpaceName: name, SpacePath: root})
			must(t, err)
			base := fmt.Sprintf("/api/spaces/%d", sp.ID)
			check("GET", base+"/browse", "")
			if j == 0 {
				sessions := base + "/files/upload-sessions"
				var session struct{ ID string }
				must(t, json.Unmarshal(check("POST", sessions, `{"filename":"browser.txt","size":5}`), &session))
				if session.ID == "" {
					t.Fatal("missing upload ID")
				}
				check("DELETE", sessions+"?id="+session.ID, "")
				code, _ := request(t, "GET", "/dav/"+name+"/missing.txt", nil, nil)
				if code != 404 {
					t.Fatalf("missing file returned %d", code)
				}
				path := "/dav/" + name + "/data.txt"
				check("PUT", path, "hello")
				if string(check("GET", path, "")) != "hello" {
					t.Fatal("download mismatch")
				}
				must(t, os.Remove(filepath.Join(root, "data.txt")))
			}
			check("GET", "/api/spaces/usage", "")
			check("DELETE", base, "")
		}
		if !testing.Short() {
			time.Sleep(time.Until(start.Add(time.Duration(i) * time.Hour / 1000)))
		}
		if i <= 3 || i%50 == 0 {
			client.CloseIdleConnections()
			time.Sleep(150 * time.Millisecond)
			sampleMemory(t, out, start, i)
		}
	}
}

func sampleMemory(t *testing.T, out string, start time.Time, i int) {
	runtime.GC()
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	// Read names only: descriptors can close before ReadDir stats them.
	dir, err := os.Open("/dev/fd")
	must(t, err)
	fds, err := dir.Readdirnames(-1)
	must(t, dir.Close())
	must(t, err)
	t.Logf("sample %d %.3f %d %d %d %d", i, time.Since(start).Seconds(), m.HeapAlloc, m.HeapObjects, runtime.NumGoroutine(), len(fds))
	for _, name := range []string{"heap", "goroutine"} {
		f, err := os.Create(filepath.Join(out, fmt.Sprintf("%s-%04d.pb.gz", name, i)))
		must(t, err)
		err = pprof.Lookup(name).WriteTo(f, 0)
		must(t, f.Close())
		must(t, err)
	}
}
