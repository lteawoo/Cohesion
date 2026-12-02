package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"taeu.kr/cohesion/internal/auth"
	"taeu.kr/cohesion/internal/space"
	store "taeu.kr/cohesion/internal/space/store"
)

const mySharesRoute = "/api/me/shares"

func shareRoute(kind store.ShareKind, id int64) string {
	return fmt.Sprintf("%s/%s/%d", mySharesRoute, kind, id)
}

func historyRoute(kind store.ShareKind, id int64) string {
	return fmt.Sprintf("%s/history/%s/%d", mySharesRoute, kind, id)
}

func (s *shareFixture) shares(view string, owner int64) []store.Share {
	s.t.Helper()
	res := s.serve("GET", mySharesRoute+"?view="+view, "", nil, owner, 200)
	if res.Header().Get("Cache-Control") != "no-store" {
		s.t.Fatal("share responses can be cached")
	}
	var list struct{ Items []store.Share }
	if err := json.Unmarshal(res.Body.Bytes(), &list); err != nil || list.Items == nil {
		s.t.Fatalf("invalid %s response: %s (%v)", view, res.Body.String(), err)
	}
	return list.Items
}

func (s *shareFixture) sql(query string, args ...any) {
	s.t.Helper()
	if _, err := s.db.Exec(query, args...); err != nil {
		s.t.Fatal(err)
	}
}

func (s *shareFixture) issueRequest(spaceID, owner int64) store.FileRequest {
	s.t.Helper()
	path := fmt.Sprintf("/api/spaces/%d/files/file-requests?folder=inbox", spaceID)
	res := s.serve("POST", path, `{"days":1,"byteLimit":6}`, nil, owner, 201)
	var link store.FileRequest
	if err := json.Unmarshal(res.Body.Bytes(), &link); err != nil || !validTransferID(link.Token) {
		s.t.Fatalf("invalid request: %s (%v)", res.Body.String(), err)
	}
	return link
}

func TestMySharesOwnerCapabilitiesAndPublicLifecycle(t *testing.T) {
	s := newShareFixture(t)
	dest := t.TempDir()
	s.spaces.spacesByID[2] = &space.Space{ID: 2, SpaceName: "Inbox", SpacePath: dest}
	s.sql(`INSERT INTO space(id,space_name,space_path) VALUES(2,'Inbox',?)`, dest)
	if err := os.Mkdir(filepath.Join(dest, "inbox"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s.files, "source.txt"), []byte("data"), 0600); err != nil {
		t.Fatal(err)
	}
	requestAllowed := true
	s.h.SetFileRequestAccess(func(_ context.Context, owner, spaceID int64) (bool, error) {
		return requestAllowed && owner == 1 && spaceID == 2, nil
	})
	download := s.issue("source.txt", 1)
	other := s.issue("source.txt", 2)
	request := s.issueRequest(2, 1)
	downloadPath, requestPath := shareRoute(store.ShareDownload, download.ID), shareRoute(store.ShareRequest, request.ID)

	s.serve("GET", mySharesRoute, "", nil, 0, 401)
	s.serve("GET", mySharesRoute+"?view=unknown", "", nil, 1, 400)
	list := s.shares("active", 1)
	byKind := make(map[store.ShareKind]store.Share)
	for _, item := range list {
		byKind[item.Kind] = item
	}
	receivedRequest, receivedDownload := byKind[store.ShareRequest], byKind[store.ShareDownload]
	if len(list) != 2 || receivedRequest.Token != request.Token || receivedRequest.Path != "inbox" || receivedRequest.SpaceName != "Inbox" || receivedRequest.ByteLimit != 6 ||
		receivedDownload.Token != download.Token || receivedDownload.Path != "source.txt" || receivedDownload.SpaceName != "test" || receivedDownload.ItemCount != 1 || receivedDownload.ByteCount != 4 {
		t.Fatal("owner list lacks metadata across spaces")
	}
	if list := s.shares("active", 2); len(list) != 1 || list[0].Token != other.Token {
		t.Fatal("account saw another owner's share")
	}
	s.serve("DELETE", downloadPath, "", nil, 2, 404)
	s.serve("DELETE", requestPath, "", nil, 2, 404)
	requestAllowed = false
	if list := s.shares("active", 1); len(list) != 1 || list[0].Kind != store.ShareDownload {
		t.Fatal("revoked space capability did not hide file request")
	}
	s.serve("DELETE", requestPath, "", nil, 1, 404)
	s.drop("GET", request.Token, "", "", -1, 404)
	requestAllowed = true

	for _, route := range []string{downloadPath, requestPath} {
		token := download.Token
		if route == requestPath {
			token = request.Token
		}
		for _, invalid := range []int64{time.Now().Unix(), time.Now().AddDate(0, 0, 366).Unix()} {
			s.serve("PATCH", route, fmt.Sprintf(`{"expires":%d}`, invalid), nil, 1, 400)
		}
		for _, expires := range []int64{time.Now().Add(time.Hour).Unix(), time.Now().AddDate(0, 0, 2).Unix()} {
			s.serve("PATCH", route, fmt.Sprintf(`{"expires":%d}`, expires), nil, 1, 204)
			list := s.shares("active", 1)
			i := slices.IndexFunc(list, func(item store.Share) bool { return item.Token == token })
			if i < 0 {
				t.Fatalf("edited share missing: %s", route)
			}
			if list[i].Expires != expires {
				t.Fatalf("edited expiry = %d, want %d", list[i].Expires, expires)
			}
		}
	}
	if body := s.download(download.Token, 200).Body.String(); body != "data" {
		t.Fatal("edited download link stopped serving its snapshot")
	}
	key := strings.Repeat("R", 32)
	s.drop("POST", request.Token, key, `{"filename":"received.txt","size":2}`, -1, 200)
	s.drop("PATCH", request.Token, key, "ok", 0, 200)
	s.drop("PUT", request.Token, key, "", -1, 200)
	s.drop("PUT", request.Token, key, "", -1, 200)

	// A legacy space manager can still close a link created by someone else.
	s.serve("DELETE", fmt.Sprintf("%s?id=%d", linkRoute, download.ID), "", nil, 2, 204)
	s.serve("DELETE", requestPath, "", nil, 1, 204)
	var retainedToken bool
	if err := s.db.QueryRow("SELECT EXISTS(SELECT 1 FROM file_requests WHERE token=?)", request.Token).Scan(&retainedToken); err != nil || retainedToken {
		t.Fatalf("closed request retained its public token: %t %v", retainedToken, err)
	}
	s.download(download.Token, 404)
	s.drop("POST", request.Token, key, `{"filename":"later.txt","size":1}`, -1, 404)
	s.serve("PATCH", downloadPath, fmt.Sprintf(`{"expires":%d}`, time.Now().Add(time.Hour).Unix()), nil, 1, 404)
	if len(s.shares("active", 1)) != 0 || len(s.shares("history", 2)) != 0 {
		t.Fatal("closed or foreign entries remained visible")
	}
	list = s.shares("history", 1)
	if len(list) != 2 || list[0].ClosedAt < list[1].ClosedAt {
		t.Fatalf("incomplete or unordered history: %+v", list)
	}
	for _, item := range list {
		if item.Expires != 0 || item.Token != "" || item.Path != "" || item.ByteLimit != 0 || item.PublicOrigin != "" ||
			item.ItemCount != 1 || item.ClosedAt <= 0 || item.Reason != store.ShareRevoked {
			t.Fatalf("unexpected historical fields: %+v", item)
		}
		if item.Kind == store.ShareRequest && item.ByteCount != 2 || item.Kind == store.ShareDownload && item.ByteCount != 4 {
			t.Fatalf("unexpected historical sizes: %+v", item)
		}
	}
	requestAllowed = false
	if list := s.shares("history", 1); len(list) != 1 || list[0].Kind != store.ShareDownload {
		t.Fatal("revoked space capability did not hide request history")
	}
	s.serve("DELETE", historyRoute(store.ShareRequest, request.ID), "", nil, 1, 404)
	requestAllowed = true
	s.serve("DELETE", historyRoute(store.ShareRequest, request.ID), "", nil, 2, 404)
	s.serve("DELETE", historyRoute(store.ShareRequest, request.ID), "", nil, 1, 204)
	s.serve("DELETE", historyRoute(store.ShareDownload, download.ID), "", nil, 1, 204)
	for path, want := range map[string]string{filepath.Join(s.files, "source.txt"): "data", filepath.Join(dest, "inbox", "received.txt"): "ok"} {
		if body, err := os.ReadFile(path); err != nil || string(body) != want {
			t.Fatalf("preserved file %s: %q, %v", path, body, err)
		}
	}
	s.restart()
	if list := s.shares("history", 1); len(list) != 0 {
		t.Fatalf("deleted history reappeared after restart: %+v", list)
	}
}

func TestMySharesOrdersAcrossShareKindsByCreationTime(t *testing.T) {
	s := newShareFixture(t)
	s.allowDrops()
	if err := os.WriteFile(filepath.Join(s.files, "source.txt"), []byte("data"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(s.files, "inbox"), 0700); err != nil {
		t.Fatal(err)
	}
	first := s.issue("source.txt", 1)
	second := s.issue("source.txt", 1)
	// Distinguish the request's timestamp from both downloads even on fast disks.
	time.Sleep(time.Millisecond)
	request := s.issueRequest(1, 1)
	list := s.shares("active", 1)
	if len(list) != 3 || list[0].Token != request.Token || list[1].Token != second.Token || list[2].Token != first.Token {
		t.Fatalf("expected newest request first, got %+v", list)
	}
}

func TestMySharesExpiryRetentionAndBundle(t *testing.T) {
	s := newShareFixture(t)
	s.allowDrops()
	for _, name := range []string{"first.txt", "second.txt"} {
		if err := os.WriteFile(filepath.Join(s.files, name), []byte("one"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(s.files, "inbox"), 0700); err != nil {
		t.Fatal(err)
	}
	var bundle store.DownloadLink
	res := s.serve("POST", linkRoute, `{"paths":["first.txt","second.txt"],"days":1}`, nil, 1, 201)
	if err := json.Unmarshal(res.Body.Bytes(), &bundle); err != nil || bundle.Name != store.BundleDownloadName {
		t.Fatal("legacy manager returned incorrect bundle name", err)
	}
	request := s.issueRequest(1, 1)
	active := s.shares("active", 1)
	i := slices.IndexFunc(active, func(item store.Share) bool { return item.Kind == store.ShareDownload })
	if len(active) != 2 || i < 0 || active[i].Name != "first.txt" || active[i].Path != "" || active[i].ItemCount != 2 || active[i].ByteCount != 6 {
		t.Fatalf("unexpected bundle summary %+v", active)
	}
	otherDownload := s.issue("first.txt", 2)
	otherRequest := s.issueRequest(1, 2)
	const retentionSeconds = 90 * 24 * 60 * 60
	now := time.Now().Unix()
	expired := now - 20
	s.sql("UPDATE download_links SET expires=?", expired)
	s.sql("UPDATE file_requests SET expires=?", expired-10)
	if len(s.shares("active", 1)) != 0 {
		t.Fatal("expired entries appeared active before cleanup")
	}
	s.download(bundle.Token, 404)
	s.drop("GET", request.Token, "", "", -1, 404)
	s.serve("PATCH", shareRoute(store.ShareRequest, request.ID), fmt.Sprintf(`{"expires":%d}`, now+3600), nil, 1, 404)
	history := s.shares("history", 1)
	if len(history) != 2 || history[0].ClosedAt != expired || history[1].ClosedAt != expired-10 || history[0].Name != "first.txt" || history[0].ItemCount != 2 {
		t.Fatalf("scheduled expiry was lost: %+v", history)
	}
	for _, item := range history {
		if item.Reason != store.ShareExpired {
			t.Fatalf("incorrect reason %+v", item)
		}
	}
	var otherClosed bool
	if err := s.db.QueryRow("SELECT closed FROM file_requests WHERE id=?", otherRequest.ID).Scan(&otherClosed); err != nil || otherClosed {
		t.Fatalf("personal history retired a different account's request: %t %v", otherClosed, err)
	}
	var otherSnapshot string
	if err := s.db.QueryRow("SELECT snapshot FROM download_links WHERE id=?", otherDownload.ID).Scan(&otherSnapshot); err != nil {
		t.Fatal("personal history retired a different account's link", err)
	}
	entries, err := os.ReadDir(s.h.transferRuntime.shared.dir)
	if err != nil || len(entries) != 1 || entries[0].Name() != otherSnapshot+".snapshot" {
		t.Fatalf("incorrect expired snapshot cleanup: %v %v", entries, err)
	}
	s.sql("UPDATE share_history SET closed_at=? WHERE kind='request' AND owner=1", now-retentionSeconds)
	s.sql("UPDATE share_history SET closed_at=? WHERE kind='download' AND owner=1", now-retentionSeconds+60)
	if history := s.shares("history", 1); len(history) != 1 || history[0].Kind != store.ShareDownload {
		t.Fatalf("90 day cutoff incorrect: %+v", history)
	}
	s.serve("DELETE", historyRoute(store.ShareRequest, request.ID), "", nil, 1, 404)
	if err := s.h.transferRuntime.store.PurgeShareHistory(t.Context(), now); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := s.db.QueryRow("SELECT COUNT(*) FROM share_history").Scan(&n); err != nil || n != 1 {
		t.Fatalf("90 day physical purge incorrect: %d (%v)", n, err)
	}
	s.restart()
	s.allowDrops()
	if history := s.shares("history", 1); len(history) != 1 || history[0].Kind != store.ShareDownload {
		t.Fatalf("expiry reappeared after restart: %+v", history)
	}
	if history := s.shares("history", 2); len(history) != 1 || history[0].Kind != store.ShareDownload || history[0].ClosedAt != expired {
		t.Fatalf("background cleanup missed the other account's expiration: %+v", history)
	}
}

func TestMySharesClosureTransactionAndRace(t *testing.T) {
	s := newShareFixture(t)
	if err := os.WriteFile(filepath.Join(s.files, "source.txt"), []byte("content"), 0600); err != nil {
		t.Fatal(err)
	}
	link := s.issue("source.txt", 1)
	route := shareRoute(store.ShareDownload, link.ID)
	s.sql(`CREATE TRIGGER fail_history BEFORE INSERT ON share_history BEGIN SELECT RAISE(ABORT, 'test failure'); END`)
	s.serve("DELETE", route, "", nil, 1, 500)
	s.download(link.Token, 200)
	s.sql("DROP TRIGGER fail_history")

	mux := http.NewServeMux()
	s.h.RegisterRoutes(mux)
	start := make(chan struct{})
	results := make(chan int, 2)
	go func() {
		<-start
		req := httptest.NewRequest("DELETE", route, nil)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req.WithContext(auth.WithClaims(req.Context(), &auth.Claims{UserID: 1})))
		results <- w.Code
	}()
	go func() {
		<-start
		req := httptest.NewRequest("DELETE", fmt.Sprintf("%s?id=%d", linkRoute, link.ID), nil)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req.WithContext(auth.WithClaims(req.Context(), &auth.Claims{UserID: 2})))
		results <- w.Code
	}()
	close(start)
	first, second := <-results, <-results
	if first+second != 204+404 || (first != 204 && second != 204) {
		t.Fatalf("conflicting close statuses: %d and %d", first, second)
	}
	s.download(link.Token, 404)
	if history := s.shares("history", 1); len(history) != 1 || history[0].Reason != store.ShareRevoked {
		t.Fatalf("race did not record one history row: %+v", history)
	}
}

func TestMySharesUpgradeOnlyRecordsPreviouslyActiveItems(t *testing.T) {
	s := newShareFixture(t)
	if err := os.WriteFile(filepath.Join(s.files, "source.txt"), []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(s.files, "inbox"), 0700); err != nil {
		t.Fatal(err)
	}
	activeDownload, expiredDownload := s.issue("source.txt", 1), s.issue("source.txt", 1)
	activeRequest, expiredRequest, revokedRequest := s.issueRequest(1, 1), s.issueRequest(1, 1), s.issueRequest(1, 1)
	s.sql(`DROP TABLE share_history;
 DROP INDEX download_links_owner_expires;
 DROP INDEX file_requests_expires;
 DROP INDEX file_requests_owner_expires`)
	s.sql("UPDATE download_links SET expires=unixepoch()-5 WHERE id=?", expiredDownload.ID)
	s.sql("UPDATE file_requests SET expires=unixepoch()-5 WHERE id=?", expiredRequest.ID)
	s.sql("UPDATE file_requests SET closed=1 WHERE id=?", revokedRequest.ID)

	s.restart()
	s.allowDrops()
	if history := s.shares("history", 1); len(history) != 0 {
		t.Fatalf("upgrade fabricated prior history: %+v", history)
	}
	s.download(activeDownload.Token, 200)
	s.download(expiredDownload.Token, 404)
	s.drop("GET", activeRequest.Token, "", "", -1, 200)
	s.drop("GET", expiredRequest.Token, "", "", -1, 404)
	s.drop("GET", revokedRequest.Token, "", "", -1, 404)
	expiry := time.Now().Unix() - 1
	s.sql("UPDATE download_links SET expires=? WHERE id=?", expiry, activeDownload.ID)
	s.sql("UPDATE file_requests SET expires=? WHERE id=?", expiry, activeRequest.ID)
	s.restart()
	s.allowDrops()
	if history := s.shares("history", 1); len(history) != 2 || history[0].ClosedAt != expiry || history[1].ClosedAt != expiry {
		t.Fatalf("restart lost history from post-upgrade expiration: %+v", history)
	}
}

func TestMySharesRequestPublicationRecoveryDoesNotRecreateDeletedHistory(t *testing.T) {
	for _, deleted := range []bool{false, true} {
		t.Run(fmt.Sprintf("deleted=%t", deleted), func(t *testing.T) {
			s := newShareFixture(t)
			s.allowDrops()
			inbox := filepath.Join(s.files, "inbox")
			if err := os.Mkdir(inbox, 0700); err != nil {
				t.Fatal(err)
			}
			link := s.issueRequest(1, 1)
			key := strings.Repeat("U", 32)
			s.drop("POST", link.Token, key, `{"filename":"recovered.txt","size":2}`, -1, 200)
			s.drop("PATCH", link.Token, key, "ok", 0, 200)
			session, err := s.h.transferRuntime.store.Session(t.Context(), submissionID(link.Token, key))
			if err != nil {
				t.Fatal(err)
			}
			// Reproduce the state after the destination hard link has been made
			// and before the receipt and final counts have committed.
			session.PublishReady, session.Destination = true, "recovered.txt"
			if err := s.h.transferRuntime.store.SaveSession(t.Context(), session); err != nil {
				t.Fatal(err)
			}
			stage, file := filepath.Join(inbox, uploadStagePrefix+session.ID), filepath.Join(inbox, session.Destination)
			if err := os.WriteFile(stage, []byte("ok"), 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.Link(stage, file); err != nil {
				t.Fatal(err)
			}
			s.serve("DELETE", shareRoute(store.ShareRequest, link.ID), "", nil, 1, 204)
			if deleted {
				s.serve("DELETE", historyRoute(store.ShareRequest, link.ID), "", nil, 1, 204)
			}
			s.restart()
			s.allowDrops()
			history := s.shares("history", 1)
			if deleted && len(history) != 0 || !deleted && (len(history) != 1 || history[0].ItemCount != 1 || history[0].ByteCount != 2) {
				t.Fatalf("publication recovery changed history incorrectly: %+v", history)
			}
			if body, err := os.ReadFile(file); err != nil || string(body) != "ok" {
				t.Fatalf("publication recovery lost the final file: %q %v", body, err)
			}
			s.assertClean()
		})
	}
}

func TestMySharesRequestCloseRacingPublication(t *testing.T) {
	s := newShareFixture(t)
	s.allowDrops()
	inbox := filepath.Join(s.files, "inbox")
	if err := os.Mkdir(inbox, 0700); err != nil {
		t.Fatal(err)
	}
	link := s.issueRequest(1, 1)
	key := strings.Repeat("Z", 32)
	s.drop("POST", link.Token, key, `{"filename":"racing.txt","size":2}`, -1, 200)
	s.drop("PATCH", link.Token, key, "ok", 0, 200)
	mux := http.NewServeMux()
	s.h.RegisterRoutes(mux)
	start := make(chan struct{})
	published, revoked := make(chan int, 1), make(chan int, 1)
	go func() {
		<-start
		req, w := httptest.NewRequest("PUT", "/api/file-drop", nil), httptest.NewRecorder()
		req.Header.Set("X-File-Request", link.Token)
		req.Header.Set("X-Submission-Key", key)
		mux.ServeHTTP(w, req)
		published <- w.Code
	}()
	go func() {
		<-start
		req, w := httptest.NewRequest("DELETE", shareRoute(store.ShareRequest, link.ID), nil), httptest.NewRecorder()
		mux.ServeHTTP(w, req.WithContext(auth.WithClaims(req.Context(), &auth.Claims{UserID: 1})))
		revoked <- w.Code
	}()
	close(start)
	publicationStatus, revocationStatus := <-published, <-revoked
	if revocationStatus != 204 || (publicationStatus != 200 && publicationStatus != 404) {
		t.Fatalf("conflicting publication and revocation statuses: %d, %d", publicationStatus, revocationStatus)
	}
	var count, size int64
	if publicationStatus == 200 {
		count, size = 1, 2
	}
	if history := s.shares("history", 1); len(history) != 1 || history[0].ItemCount != count || history[0].ByteCount != size {
		t.Fatalf("history totals disagreed with publication %d: %+v", publicationStatus, history)
	}
	if body, err := os.ReadFile(filepath.Join(inbox, "racing.txt")); count == 1 && (err != nil || string(body) != "ok") || count == 0 && !os.IsNotExist(err) {
		t.Fatalf("destination disagreed with publication %d: %q %v", publicationStatus, body, err)
	}
	if err := s.h.transferRuntime.expireUploadSessions(t.Context()); err != nil {
		t.Fatal(err)
	}
	s.assertClean()
}
