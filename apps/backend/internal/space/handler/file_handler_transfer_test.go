package handler

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"taeu.kr/cohesion/internal/platform/web"
	"testing"
	"time"

	"taeu.kr/cohesion/internal/space"
)

type fakeTransferSpaceStore struct {
	spacesByID map[int64]*space.Space
}

func writePatternFile(path string, size int) error {
	data := make([]byte, size)
	for index := range data {
		data[index] = byte(index % 251)
	}
	return os.WriteFile(path, data, 0o644)
}

func (f *fakeTransferSpaceStore) GetAll(ctx context.Context) ([]*space.Space, error) {
	return nil, errors.New("not implemented")
}

func (f *fakeTransferSpaceStore) GetByName(ctx context.Context, name string) (*space.Space, error) {
	return nil, errors.New("not implemented")
}

func (f *fakeTransferSpaceStore) GetByID(ctx context.Context, id int64) (*space.Space, error) {
	spaceData, ok := f.spacesByID[id]
	if !ok {
		return nil, errors.New("space not found")
	}
	return spaceData, nil
}

func (f *fakeTransferSpaceStore) Create(ctx context.Context, req *space.CreateSpaceRequest) (*space.Space, error) {
	return nil, errors.New("not implemented")
}

func (f *fakeTransferSpaceStore) Delete(ctx context.Context, id int64) error {
	return errors.New("not implemented")
}

func TestHandleFileDownload_SupportsRangeRequests(t *testing.T) {
	spaceRoot := t.TempDir()
	if err := os.WriteFile(filepath.Join(spaceRoot, "report.bin"), []byte("0123456789"), 0o644); err != nil {
		t.Fatalf("failed to seed download file: %v", err)
	}

	store := &fakeTransferSpaceStore{
		spacesByID: map[int64]*space.Space{
			1: {
				ID:        1,
				SpaceName: "Transfer",
				SpacePath: spaceRoot,
			},
		},
	}
	handler := NewHandler(space.NewService(store), nil, &allowAllSpaceAccessService{})

	req := httptest.NewRequest(http.MethodGet, "/api/spaces/1/files/download?path=report.bin", nil)
	req.Header.Set("Range", "bytes=2-5")
	rec := httptest.NewRecorder()

	webErr := handler.handleFileDownload(rec, req, 1)
	if webErr != nil {
		t.Fatalf("unexpected web error: %+v", webErr)
	}

	resp := rec.Result()
	if resp.StatusCode != http.StatusPartialContent {
		t.Fatalf("expected status %d, got %d", http.StatusPartialContent, resp.StatusCode)
	}
	if contentRange := resp.Header.Get("Content-Range"); contentRange != "bytes 2-5/10" {
		t.Fatalf("unexpected content-range: %q", contentRange)
	}
	body := rec.Body.String()
	if body != "2345" {
		t.Fatalf("expected partial body %q, got %q", "2345", body)
	}
}

func TestHandleDownloadByTicket_SupportsRangeRequests(t *testing.T) {
	spaceRoot := t.TempDir()
	filePath := filepath.Join(spaceRoot, "report.bin")
	if err := os.WriteFile(filePath, []byte("abcdefghij"), 0o644); err != nil {
		t.Fatalf("failed to seed ticket file: %v", err)
	}

	store := &fakeTransferSpaceStore{
		spacesByID: map[int64]*space.Space{
			1: {
				ID:        1,
				SpaceName: "Transfer",
				SpacePath: spaceRoot,
			},
		},
	}
	handler := NewHandler(space.NewService(store), nil, &allowAllSpaceAccessService{})

	spaceID := int64(1)
	ticket, err := handler.issueDownloadTicket("tester", filePath, "report.bin", "file.download-ticket", &spaceID, "application/octet-stream", 10, false)
	if err != nil {
		t.Fatalf("failed to issue download ticket: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/downloads/%s", ticket.Token), nil)
	req.Header.Set("Range", "bytes=3-6")
	req = withClaims(req, "tester")
	rec := httptest.NewRecorder()

	webErr := handler.handleDownloadByTicket(rec, req)
	if webErr != nil {
		t.Fatalf("unexpected web error: %+v", webErr)
	}

	resp := rec.Result()
	if resp.StatusCode != http.StatusPartialContent {
		t.Fatalf("expected status %d, got %d", http.StatusPartialContent, resp.StatusCode)
	}
	if contentRange := resp.Header.Get("Content-Range"); contentRange != "bytes 3-6/10" {
		t.Fatalf("unexpected content-range: %q", contentRange)
	}
	if rec.Body.String() != "defg" {
		t.Fatalf("expected partial body %q, got %q", "defg", rec.Body.String())
	}
}

func TestHandleDownloadByTicket_RemoveAfterUseArtifactsRemainUntilTicketExpiry(t *testing.T) {
	spaceRoot := t.TempDir()
	filePath := filepath.Join(spaceRoot, "archive.zip")
	if err := os.WriteFile(filePath, []byte("zip-bytes"), 0o644); err != nil {
		t.Fatalf("failed to seed archive file: %v", err)
	}

	store := &fakeTransferSpaceStore{
		spacesByID: map[int64]*space.Space{
			1: {
				ID:        1,
				SpaceName: "Transfer",
				SpacePath: spaceRoot,
			},
		},
	}
	handler := NewHandler(space.NewService(store), nil, &allowAllSpaceAccessService{})

	spaceID := int64(1)
	ticket, err := handler.issueDownloadTicket("tester", filePath, "archive.zip", "file.archive-download-ticket", &spaceID, "application/zip", 9, true)
	if err != nil {
		t.Fatalf("failed to issue archive download ticket: %v", err)
	}

	firstReq := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/downloads/%s", ticket.Token), nil)
	firstReq = withClaims(firstReq, "tester")
	firstRec := httptest.NewRecorder()
	if webErr := handler.handleDownloadByTicket(firstRec, firstReq); webErr != nil {
		t.Fatalf("unexpected first download web error: %+v", webErr)
	}
	if _, err := os.Stat(filePath); err != nil {
		t.Fatalf("expected archive artifact to remain after first download, got %v", err)
	}

	secondReq := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/downloads/%s", ticket.Token), nil)
	secondReq.Header.Set("Range", "bytes=0-2")
	secondReq = withClaims(secondReq, "tester")
	secondRec := httptest.NewRecorder()
	if webErr := handler.handleDownloadByTicket(secondRec, secondReq); webErr != nil {
		t.Fatalf("unexpected second download web error: %+v", webErr)
	}
	if secondRec.Code != http.StatusPartialContent {
		t.Fatalf("expected second request to support range, got %d", secondRec.Code)
	}

	handler.ticketStore.mu.Lock()
	expiredTicket := handler.ticketStore.byToken[ticket.Token]
	expiredTicket.ExpiresAt = time.Now().Add(-time.Millisecond)
	handler.ticketStore.byToken[ticket.Token] = expiredTicket
	handler.ticketStore.mu.Unlock()
	handler.ticketStore.cleanup(time.Now())

	if _, err := os.Stat(filePath); !os.IsNotExist(err) {
		t.Fatalf("expected archive artifact to be removed after ticket expiry, err=%v", err)
	}
}

func TestArchiveDownloadJobLifecycle(t *testing.T) {
	spaceRoot := t.TempDir()
	docsDir := filepath.Join(spaceRoot, "docs")
	if err := os.MkdirAll(filepath.Join(docsDir, "nested"), 0o755); err != nil {
		t.Fatalf("failed to create archive directory: %v", err)
	}
	if err := os.WriteFile(filepath.Join(docsDir, "guide.txt"), []byte("guide"), 0o644); err != nil {
		t.Fatalf("failed to seed guide file: %v", err)
	}
	if err := os.WriteFile(filepath.Join(docsDir, "nested", "notes.txt"), []byte("notes"), 0o644); err != nil {
		t.Fatalf("failed to seed notes file: %v", err)
	}

	store := &fakeTransferSpaceStore{
		spacesByID: map[int64]*space.Space{
			1: {
				ID:        1,
				SpaceName: "Archive",
				SpacePath: spaceRoot,
			},
		},
	}
	handler := NewHandler(space.NewService(store), nil, &allowAllSpaceAccessService{})
	handler.archiveDownloads = newArchiveDownloadManager(1, 100*time.Millisecond)

	createBody, err := json.Marshal(map[string]any{
		"paths": []string{"docs"},
	})
	if err != nil {
		t.Fatalf("failed to marshal create body: %v", err)
	}
	createReq := httptest.NewRequest(http.MethodPost, "/api/spaces/1/files/archive-downloads", bytes.NewReader(createBody))
	createReq.Header.Set("Content-Type", "application/json")
	createReq = withClaims(createReq, "tester")
	createRec := httptest.NewRecorder()

	webErr := handler.handleArchiveDownloadCreate(createRec, createReq, 1)
	if webErr != nil {
		t.Fatalf("unexpected create web error: %+v", webErr)
	}
	if createRec.Code != http.StatusAccepted {
		t.Fatalf("expected status %d, got %d", http.StatusAccepted, createRec.Code)
	}

	var createPayload archiveDownloadStatusResponse
	if err := json.NewDecoder(createRec.Body).Decode(&createPayload); err != nil {
		t.Fatalf("failed to decode archive create response: %v", err)
	}
	if createPayload.JobID == "" {
		t.Fatal("expected archive job id")
	}

	var statusPayload archiveDownloadStatusResponse
	deadline := time.Now().Add(2 * time.Second)
	for {
		statusReq := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/spaces/1/files/archive-downloads?jobId=%s", createPayload.JobID), nil)
		statusReq = withClaims(statusReq, "tester")
		statusRec := httptest.NewRecorder()
		webErr = handler.handleArchiveDownloadStatus(statusRec, statusReq, 1)
		if webErr != nil {
			t.Fatalf("unexpected status web error: %+v", webErr)
		}
		if err := json.NewDecoder(statusRec.Body).Decode(&statusPayload); err != nil {
			t.Fatalf("failed to decode archive status response: %v", err)
		}
		if statusPayload.Status == string(archiveDownloadStateReady) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("archive job did not reach ready state: %+v", statusPayload)
		}
		time.Sleep(20 * time.Millisecond)
	}

	if statusPayload.TotalItems < 2 {
		t.Fatalf("expected archive to report processed items, got %+v", statusPayload)
	}
	if statusPayload.ProcessedItems != statusPayload.TotalItems {
		t.Fatalf("expected archive to finish all items, got %+v", statusPayload)
	}

	ticketBody, err := json.Marshal(map[string]string{"jobId": createPayload.JobID})
	if err != nil {
		t.Fatalf("failed to marshal ticket body: %v", err)
	}
	ticketReq := httptest.NewRequest(http.MethodPost, "/api/spaces/1/files/archive-download-ticket", bytes.NewReader(ticketBody))
	ticketReq.Header.Set("Content-Type", "application/json")
	ticketReq = withClaims(ticketReq, "tester")
	ticketRec := httptest.NewRecorder()

	webErr = handler.handleArchiveDownloadTicket(ticketRec, ticketReq, 1)
	if webErr != nil {
		t.Fatalf("unexpected ticket web error: %+v", webErr)
	}
	if ticketRec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, ticketRec.Code)
	}

	var ticketPayload struct {
		DownloadURL string `json:"downloadUrl"`
		FileName    string `json:"fileName"`
	}
	if err := json.NewDecoder(ticketRec.Body).Decode(&ticketPayload); err != nil {
		t.Fatalf("failed to decode ticket response: %v", err)
	}
	if !strings.HasPrefix(ticketPayload.DownloadURL, "/api/downloads/") {
		t.Fatalf("unexpected download URL: %q", ticketPayload.DownloadURL)
	}
	if ticketPayload.FileName != "docs.zip" {
		t.Fatalf("expected archive file name docs.zip, got %q", ticketPayload.FileName)
	}

	handler.archiveDownloads.updateJob(createPayload.JobID, func(job *archiveDownloadJob) {
		job.ExpiresAt = time.Now().Add(-time.Millisecond)
	})
	handler.cleanupArchiveDownloadJobs()

	expiredReq := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/spaces/1/files/archive-downloads?jobId=%s", createPayload.JobID), nil)
	expiredReq = withClaims(expiredReq, "tester")
	expiredRec := httptest.NewRecorder()
	webErr = handler.handleArchiveDownloadStatus(expiredRec, expiredReq, 1)
	if webErr != nil {
		t.Fatalf("unexpected expired status web error: %+v", webErr)
	}

	var expiredPayload archiveDownloadStatusResponse
	if err := json.NewDecoder(expiredRec.Body).Decode(&expiredPayload); err != nil {
		t.Fatalf("failed to decode expired archive status: %v", err)
	}
	if expiredPayload.Status != string(archiveDownloadStateExpired) {
		t.Fatalf("expected expired status, got %+v", expiredPayload)
	}

	expiredTicketReq := httptest.NewRequest(http.MethodPost, "/api/spaces/1/files/archive-download-ticket", bytes.NewReader(ticketBody))
	expiredTicketReq.Header.Set("Content-Type", "application/json")
	expiredTicketReq = withClaims(expiredTicketReq, "tester")
	expiredTicketRec := httptest.NewRecorder()
	webErr = handler.handleArchiveDownloadTicket(expiredTicketRec, expiredTicketReq, 1)
	if webErr == nil {
		t.Fatal("expected archive ticket request to fail after expiration")
	}
	if webErr.Code != http.StatusGone {
		t.Fatalf("expected status %d, got %+v", http.StatusGone, webErr)
	}
}

func TestArchiveDownloadJobRunningCancelStopsPreparationAndRejectsTickets(t *testing.T) {
	spaceRoot := t.TempDir()
	docsDir := filepath.Join(spaceRoot, "docs")
	if err := os.MkdirAll(docsDir, 0o755); err != nil {
		t.Fatalf("failed to create archive directory: %v", err)
	}
	if err := writePatternFile(filepath.Join(docsDir, "large.bin"), 24*1024*1024); err != nil {
		t.Fatalf("failed to seed large archive file: %v", err)
	}

	store := &fakeTransferSpaceStore{
		spacesByID: map[int64]*space.Space{
			1: {
				ID:        1,
				SpaceName: "Archive",
				SpacePath: spaceRoot,
			},
		},
	}
	handler := NewHandler(space.NewService(store), nil, &allowAllSpaceAccessService{})
	handler.archiveDownloads = newArchiveDownloadManager(1, 2*time.Second)

	createBody, err := json.Marshal(map[string]any{
		"paths": []string{"docs"},
	})
	if err != nil {
		t.Fatalf("failed to marshal create body: %v", err)
	}
	createReq := httptest.NewRequest(http.MethodPost, "/api/spaces/1/files/archive-downloads", bytes.NewReader(createBody))
	createReq.Header.Set("Content-Type", "application/json")
	createReq = withClaims(createReq, "tester")
	createRec := httptest.NewRecorder()

	if webErr := handler.handleArchiveDownloadCreate(createRec, createReq, 1); webErr != nil {
		t.Fatalf("unexpected create web error: %+v", webErr)
	}

	var createPayload archiveDownloadStatusResponse
	if err := json.NewDecoder(createRec.Body).Decode(&createPayload); err != nil {
		t.Fatalf("failed to decode archive create response: %v", err)
	}

	deadline := time.Now().Add(3 * time.Second)
	for {
		statusReq := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/spaces/1/files/archive-downloads?jobId=%s", createPayload.JobID), nil)
		statusReq = withClaims(statusReq, "tester")
		statusRec := httptest.NewRecorder()
		if webErr := handler.handleArchiveDownloadStatus(statusRec, statusReq, 1); webErr != nil {
			t.Fatalf("unexpected status web error: %+v", webErr)
		}

		var statusPayload archiveDownloadStatusResponse
		if err := json.NewDecoder(statusRec.Body).Decode(&statusPayload); err != nil {
			t.Fatalf("failed to decode archive status response: %v", err)
		}
		if statusPayload.Status == string(archiveDownloadStateRunning) {
			break
		}
		if statusPayload.Status == string(archiveDownloadStateReady) {
			t.Fatalf("archive job reached ready before running cancel could be tested: %+v", statusPayload)
		}
		if time.Now().After(deadline) {
			t.Fatalf("archive job did not reach running state: %+v", statusPayload)
		}
		time.Sleep(10 * time.Millisecond)
	}

	cancelReq := httptest.NewRequest(http.MethodDelete, fmt.Sprintf("/api/spaces/1/files/archive-downloads?jobId=%s", createPayload.JobID), nil)
	cancelReq = withClaims(cancelReq, "tester")
	cancelRec := httptest.NewRecorder()
	if webErr := handler.handleArchiveDownloadCancel(cancelRec, cancelReq, 1); webErr != nil {
		t.Fatalf("unexpected cancel web error: %+v", webErr)
	}

	var cancelPayload archiveDownloadStatusResponse
	if err := json.NewDecoder(cancelRec.Body).Decode(&cancelPayload); err != nil {
		t.Fatalf("failed to decode cancel response: %v", err)
	}
	if cancelPayload.Status != string(archiveDownloadStateCanceled) {
		t.Fatalf("expected canceled status, got %+v", cancelPayload)
	}

	time.Sleep(100 * time.Millisecond)

	statusReq := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/spaces/1/files/archive-downloads?jobId=%s", createPayload.JobID), nil)
	statusReq = withClaims(statusReq, "tester")
	statusRec := httptest.NewRecorder()
	if webErr := handler.handleArchiveDownloadStatus(statusRec, statusReq, 1); webErr != nil {
		t.Fatalf("unexpected final status web error: %+v", webErr)
	}

	var statusPayload archiveDownloadStatusResponse
	if err := json.NewDecoder(statusRec.Body).Decode(&statusPayload); err != nil {
		t.Fatalf("failed to decode final archive status response: %v", err)
	}
	if statusPayload.Status != string(archiveDownloadStateCanceled) {
		t.Fatalf("expected canceled status after running cancel, got %+v", statusPayload)
	}
	if statusPayload.ArtifactSize != 0 {
		t.Fatalf("expected canceled archive to expose no artifact, got %+v", statusPayload)
	}

	ticketBody, err := json.Marshal(map[string]string{"jobId": createPayload.JobID})
	if err != nil {
		t.Fatalf("failed to marshal ticket body: %v", err)
	}
	ticketReq := httptest.NewRequest(http.MethodPost, "/api/spaces/1/files/archive-download-ticket", bytes.NewReader(ticketBody))
	ticketReq.Header.Set("Content-Type", "application/json")
	ticketReq = withClaims(ticketReq, "tester")
	ticketRec := httptest.NewRecorder()
	webErr := handler.handleArchiveDownloadTicket(ticketRec, ticketReq, 1)
	if webErr == nil {
		t.Fatal("expected canceled archive ticket request to fail")
	}
	if webErr.Code != http.StatusConflict {
		t.Fatalf("expected status %d, got %+v", http.StatusConflict, webErr)
	}
}

func TestArchiveDownloadJobReadyCancelRemovesArtifact(t *testing.T) {
	spaceRoot := t.TempDir()
	docsDir := filepath.Join(spaceRoot, "docs")
	if err := os.MkdirAll(docsDir, 0o755); err != nil {
		t.Fatalf("failed to create archive directory: %v", err)
	}
	if err := os.WriteFile(filepath.Join(docsDir, "guide.txt"), []byte("guide"), 0o644); err != nil {
		t.Fatalf("failed to seed guide file: %v", err)
	}

	store := &fakeTransferSpaceStore{
		spacesByID: map[int64]*space.Space{
			1: {
				ID:        1,
				SpaceName: "Archive",
				SpacePath: spaceRoot,
			},
		},
	}
	handler := NewHandler(space.NewService(store), nil, &allowAllSpaceAccessService{})
	handler.archiveDownloads = newArchiveDownloadManager(1, time.Second)

	createBody, err := json.Marshal(map[string]any{
		"paths": []string{"docs"},
	})
	if err != nil {
		t.Fatalf("failed to marshal create body: %v", err)
	}
	createReq := httptest.NewRequest(http.MethodPost, "/api/spaces/1/files/archive-downloads", bytes.NewReader(createBody))
	createReq.Header.Set("Content-Type", "application/json")
	createReq = withClaims(createReq, "tester")
	createRec := httptest.NewRecorder()
	if webErr := handler.handleArchiveDownloadCreate(createRec, createReq, 1); webErr != nil {
		t.Fatalf("unexpected create web error: %+v", webErr)
	}

	var createPayload archiveDownloadStatusResponse
	if err := json.NewDecoder(createRec.Body).Decode(&createPayload); err != nil {
		t.Fatalf("failed to decode archive create response: %v", err)
	}

	deadline := time.Now().Add(2 * time.Second)
	var readyJob *archiveDownloadJob
	for {
		job, webErr := handler.archiveDownloads.getJob(createPayload.JobID, "tester")
		if webErr != nil {
			t.Fatalf("unexpected archive getJob error: %+v", webErr)
		}
		if job.State == archiveDownloadStateReady {
			readyJob = job
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("archive job did not reach ready state: %+v", job)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if readyJob == nil || strings.TrimSpace(readyJob.ArtifactPath) == "" {
		t.Fatalf("expected ready archive artifact path, got %+v", readyJob)
	}
	if _, err := os.Stat(readyJob.ArtifactPath); err != nil {
		t.Fatalf("expected ready archive artifact to exist, got %v", err)
	}

	cancelReq := httptest.NewRequest(http.MethodDelete, fmt.Sprintf("/api/spaces/1/files/archive-downloads?jobId=%s", createPayload.JobID), nil)
	cancelReq = withClaims(cancelReq, "tester")
	cancelRec := httptest.NewRecorder()
	if webErr := handler.handleArchiveDownloadCancel(cancelRec, cancelReq, 1); webErr != nil {
		t.Fatalf("unexpected cancel web error: %+v", webErr)
	}

	if _, err := os.Stat(readyJob.ArtifactPath); !os.IsNotExist(err) {
		t.Fatalf("expected ready archive artifact to be removed on cancel, err=%v", err)
	}
}

func TestFolderZIPIncludesOnlyPublishedFiles(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "report.txt"), []byte("report"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, spaceTrashDirectoryName), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, spaceTrashDirectoryName, "archived"), []byte("prior"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, uploadStagePrefix+"pending"), []byte("draft"), 0600); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	if err := folderZIP(t.Context(), spaceTree(root), root, zw); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	if len(zr.File) != 1 || zr.File[0].Name != "report.txt" {
		t.Fatalf("unexpected entries %v", zr.File)
	}
}

func TestTicketArchiveCleanupAtStartup(t *testing.T) {
	root := t.TempDir()
	state := filepath.Join(root, "state")
	db := openTransferTestDB(t, filepath.Join(root, "db"))
	runtime := openTransferTestRuntime(t, db, nil, state)
	h := NewHandler(nil, nil, nil)
	h.SetTransferRuntime(runtime)
	path, _, err := h.buildZipTempArchive(func(w *zip.Writer) *web.Error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(path) != runtime.tickets {
		t.Fatalf("unexpected zip path %s", path)
	}
	openTransferTestRuntime(t, db, nil, state)
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("unexpected remaining file: %v", err)
	}
}

func TestTicketRequiresCurrentSpaceReadPermission(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "notes.txt")
	if err := os.WriteFile(path, []byte("notes"), 0600); err != nil {
		t.Fatal(err)
	}
	access := &fakeSpaceAccessService{allowed: true}
	id := int64(1)
	store := &fakeTransferSpaceStore{spacesByID: map[int64]*space.Space{id: {ID: id, SpacePath: root}}}
	h := NewHandler(space.NewService(store), nil, access)
	ticket, err := h.issueDownloadTicket("tester", path, "notes.txt", "file.download-ticket", &id, "text/plain", 5, false)
	if err != nil {
		t.Fatal(err)
	}
	req := withClaims(httptest.NewRequest(http.MethodGet, "/api/downloads/"+ticket.Token, nil), "tester")
	if err := h.handleDownloadByTicket(httptest.NewRecorder(), req); err != nil {
		t.Fatal(err)
	}
	access.allowed = false
	if err := h.handleDownloadByTicket(httptest.NewRecorder(), req); err == nil || err.Code != http.StatusForbidden {
		t.Fatalf("expected revoked permission to be enforced: %v", err)
	}
}

func TestTicketRedemptionRejectsNewlyProtectedStorage(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "report.txt")
	if err := os.WriteFile(source, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	id := int64(1)
	st := &fakeTransferSpaceStore{spacesByID: map[int64]*space.Space{id: {ID: id, SpacePath: root}}}
	spaces := space.NewService(st)
	h := NewHandler(spaces, nil, &allowAllSpaceAccessService{})
	direct, err := h.issueDownloadTicket("tester", source, "report.txt", "file.download-ticket", &id, "text/plain", 7, false)
	if err != nil {
		t.Fatal(err)
	}
	artifact := filepath.Join(t.TempDir(), "report.zip")
	archive, err := h.issueDownloadTicket("tester", artifact, "report.zip", "file.archive-download-ticket", &id, "application/zip", 10, true)
	if err != nil {
		t.Fatal(err)
	}

	spaces.SetInternalStorageRoots(root)
	for _, ticket := range []*downloadTicket{direct, archive} {
		req := withClaims(httptest.NewRequest(http.MethodGet, "/api/downloads/"+ticket.Token, nil), "tester")
		if err := h.handleDownloadByTicket(httptest.NewRecorder(), req); err == nil || err.Code != http.StatusForbidden {
			t.Fatalf("%s must reject protected storage: %v", ticket.Action, err)
		}
	}
}

func TestTicketSurvivesHTTPHandlerReplacementUntilExpiry(t *testing.T) {
	root := t.TempDir()
	db := openTransferTestDB(t, filepath.Join(root, "db"))
	id := int64(1)
	files := filepath.Join(root, "files")
	store := &fakeTransferSpaceStore{spacesByID: map[int64]*space.Space{id: {ID: id, SpacePath: files}}}
	spaces := space.NewService(store)
	runtime := openTransferTestRuntime(t, db, nil, filepath.Join(root, "state"))
	handler := func() *Handler {
		h := NewHandler(spaces, nil, &allowAllSpaceAccessService{})
		h.SetTransferRuntime(runtime)
		return h
	}
	first := handler()
	artifact, _, webErr := first.buildZipTempArchive(func(w *zip.Writer) *web.Error { return nil })
	if webErr != nil {
		t.Fatal(webErr)
	}
	name := "Quarterly report.zip "
	ticket, err := first.issueDownloadTicket("tester", artifact, name, "file.download-multiple-ticket", &id, "application/zip", 0, true)
	if err != nil {
		t.Fatal(err)
	}
	replacement := handler()
	req := withClaims(httptest.NewRequest(http.MethodGet, "/api/downloads/"+ticket.Token, nil), "tester")
	rec := httptest.NewRecorder()
	if err := replacement.handleDownloadByTicket(rec, req); err != nil {
		t.Fatal(err)
	}
	disposition, params, err := mime.ParseMediaType(rec.Header().Get("Content-Disposition"))
	if err != nil || disposition != "attachment" || params["filename"] != name {
		t.Fatalf("download name: %v, %v", params, err)
	}
	replacement.ticketStore.cleanup(ticket.ExpiresAt)
	if _, err := os.Stat(artifact); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expired ZIP remains: %v", err)
	}
	if _, err := replacement.getDownloadTicketForOwner(ticket.Token, "tester"); err == nil || err.Code != http.StatusNotFound {
		t.Fatalf("expired ticket: %v", err)
	}
}

func TestArchiveWalkStopsAtCancellation(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"one", "two", "three"} {
		if err := os.WriteFile(filepath.Join(root, name), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	source := archiveDownloadSource{Tree: spaceTree(root), AbsPath: root}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	visited := 0
	err := walkArchive(ctx, source, func(archiveZipEntry) error {
		visited++
		cancel()
		return nil
	})
	if !errors.Is(err, context.Canceled) || visited != 1 {
		t.Fatalf("visited %d, error %v", visited, err)
	}
	entries, _, _, err := scanArchiveZipEntries(ctx, []archiveDownloadSource{source})
	if !errors.Is(err, context.Canceled) || len(entries) != 0 {
		t.Fatalf("canceled scan returned %d entries, error %v", len(entries), err)
	}
}

func TestArchiveFailureReleasesWorkerAndRetry(t *testing.T) {
	f := newSessionFixture(t)
	m := f.h.archiveDownloads
	file := filepath.Join(f.files, "source.txt")
	run := func(want archiveDownloadState) *archiveDownloadJob {
		t.Helper()
		job, err := m.createJob("tester", 1, "request", []string{"source.txt"}, "report.zip")
		if err != nil {
			t.Fatal(err)
		}
		defer job.cancel()
		f.h.runArchiveDownloadJob(job.ID, job.ctx, job.Owner, 1, job.RequestID, job.FileName, []archiveDownloadSource{{Tree: spaceTree(f.files), AbsPath: file, BaseName: "source.txt"}})
		got, webErr := m.getJob(job.ID, job.Owner)
		if webErr != nil || got.State != want || len(m.workers) != 0 {
			t.Fatalf("job=%+v err=%v active=%d", got, webErr, len(m.workers))
		}
		return got
	}
	failed := run(archiveDownloadStateFailed)
	if failed.FailureReason == "" || failed.ArtifactPath != "" || failed.ExpiresAt.IsZero() {
		t.Fatalf("invalid failure %+v", failed)
	}
	if _, err := os.Stat(m.artifactPath(failed.ID)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("data"), 0600); err != nil {
		t.Fatal(err)
	}
	ready := run(archiveDownloadStateReady)
	if ready.ProcessedSourceBytes != 4 || ready.ArtifactSize == 0 {
		t.Fatalf("retry %+v", ready)
	}
	m.cleanupExpiredJobsLocked(ready.ExpiresAt.Add(2 * m.ttl))
	if len(m.jobs) != 0 {
		t.Fatal("expired jobs retained")
	}
	if entries, err := os.ReadDir(m.dir); err != nil || len(entries) != 0 {
		t.Fatalf("artifacts %v, error %v", entries, err)
	}
}

type disconnectedDownload struct{ http.ResponseWriter }

func (disconnectedDownload) Write([]byte) (int, error) { return 0, context.Canceled }

func TestDownloadDisconnectAndRetry(t *testing.T) {
	f := newSessionFixture(t)
	file := filepath.Join(f.files, "source.txt")
	if err := os.WriteFile(file, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	broken := disconnectedDownload{httptest.NewRecorder()}
	tree := spaceTree(f.files)
	if err := f.h.streamFileDownload(broken, req, tree, file); err != nil {
		t.Fatal(err)
	}
	if err := f.h.downloadFolderAsZip(broken, req, tree, f.files, "report"); err == nil || !errors.Is(err.Err, context.Canceled) {
		t.Fatalf("disconnect %v", err)
	}
	if files, err := os.ReadDir(f.h.transferRuntime.tickets); err != nil || len(files) != 0 {
		t.Fatalf("temporary files %v, error %v", files, err)
	}
	rec := httptest.NewRecorder()
	req.Header.Set("Range", "bytes=3-")
	if err := f.h.streamFileDownload(rec, req, tree, file); err != nil || rec.Code != 206 || rec.Body.String() != "ginal" {
		t.Fatalf("retry %d %q %v", rec.Code, rec.Body.String(), err)
	}
}
