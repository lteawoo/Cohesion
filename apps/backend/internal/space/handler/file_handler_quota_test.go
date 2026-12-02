package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"taeu.kr/cohesion/internal/space"
)

type fakeQuotaSpaceStore struct {
	spacesByID map[int64]*space.Space
}

func (f *fakeQuotaSpaceStore) GetAll(ctx context.Context) ([]*space.Space, error) {
	items := make([]*space.Space, 0, len(f.spacesByID))
	for _, item := range f.spacesByID {
		items = append(items, item)
	}
	return items, nil
}

func (f *fakeQuotaSpaceStore) GetByName(ctx context.Context, name string) (*space.Space, error) {
	return nil, errors.New("not implemented")
}

func (f *fakeQuotaSpaceStore) GetByID(ctx context.Context, id int64) (*space.Space, error) {
	spaceData, ok := f.spacesByID[id]
	if !ok {
		return nil, errors.New("space not found")
	}
	return spaceData, nil
}

func (f *fakeQuotaSpaceStore) Create(ctx context.Context, req *space.CreateSpaceRequest) (*space.Space, error) {
	return nil, errors.New("not implemented")
}

func (f *fakeQuotaSpaceStore) Delete(ctx context.Context, id int64) error {
	return errors.New("not implemented")
}

func TestHandleFileUpload_BlockWhenQuotaExceeded(t *testing.T) {
	spaceRoot := t.TempDir()
	if err := os.WriteFile(filepath.Join(spaceRoot, "seed.bin"), []byte("12345"), 0o644); err != nil {
		t.Fatalf("failed to prepare seed file: %v", err)
	}

	quota := int64(5)
	store := &fakeQuotaSpaceStore{
		spacesByID: map[int64]*space.Space{
			1: {
				ID:         1,
				SpaceName:  "Quota",
				SpacePath:  spaceRoot,
				QuotaBytes: &quota,
			},
		},
	}

	handler := NewHandler(space.NewService(store), nil, nil)
	req := newUploadRequest(t, "new.bin", "x", nil)
	rec := httptest.NewRecorder()

	webErr := handler.handleFileUpload(rec, req, 1)
	if webErr == nil {
		t.Fatal("expected quota exceeded error")
	}
	if webErr.Code != http.StatusInsufficientStorage {
		t.Fatalf("expected status %d, got %d", http.StatusInsufficientStorage, webErr.Code)
	}

	if _, err := os.Stat(filepath.Join(spaceRoot, "new.bin")); !os.IsNotExist(err) {
		t.Fatalf("upload target file should not be created when quota exceeded, err=%v", err)
	}
}

func TestMultipartUploadStreamsWithinRemainingQuota(t *testing.T) {
	for _, pathFirst := range []bool{false, true} {
		name := "file before path"
		if pathFirst {
			name = "path first without size"
		}
		t.Run(name, func(t *testing.T) {
			f := newSessionFixture(t)
			if err := os.WriteFile(filepath.Join(f.files, "existing"), []byte("123"), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := f.h.quotaService.AcquireWriteReservation(t.Context(), 1, "active", 4); err != nil {
				t.Fatal(err)
			}

			var body bytes.Buffer
			form := multipart.NewWriter(&body)
			writePath := func() {
				t.Helper()
				if err := form.WriteField("path", ""); err != nil {
					t.Fatal(err)
				}
			}
			if pathFirst {
				writePath()
			}
			part, err := form.CreateFormFile("file", "oversized.bin")
			if err != nil {
				t.Fatal(err)
			}
			const payloadSize = 1 << 20
			if _, err := part.Write(bytes.Repeat([]byte("x"), payloadSize)); err != nil {
				t.Fatal(err)
			}
			if !pathFirst {
				writePath()
			}
			if err := form.Close(); err != nil {
				t.Fatal(err)
			}

			stream := bytes.NewReader(body.Bytes())
			req := httptest.NewRequest(http.MethodPost, "/api/spaces/1/files/upload", io.NopCloser(stream))
			req.Header.Set("Content-Type", form.FormDataContentType())
			webErr := f.h.handleFileUpload(httptest.NewRecorder(), req, 1)
			var quotaErr *space.QuotaExceededError
			if webErr == nil || webErr.Code != http.StatusInsufficientStorage || !errors.As(webErr.Err, &quotaErr) {
				t.Fatalf("expected streaming 507, got %v", webErr)
			}
			if quotaErr.UsedBytes != 7 || quotaErr.QuotaBytes != 10 || quotaErr.DeltaBytes != 4 {
				t.Fatalf("stream was not capped at the three remaining bytes: %+v", quotaErr)
			}
			if consumed := body.Len() - stream.Len(); consumed > 64<<10 {
				t.Fatalf("read %d of %d payload bytes before rejecting", consumed, payloadSize)
			}
			f.h.quotaService.ReleaseWriteReservation("active")
			f.assertClean()
			if _, err := os.Stat(filepath.Join(f.files, "oversized.bin")); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("oversized upload was published: %v", err)
			}
		})
	}
}

func TestHandleFileCopy_FailedWithQuotaExceededCode(t *testing.T) {
	spaceRoot := t.TempDir()
	srcDir := filepath.Join(spaceRoot, "src")
	dstDir := filepath.Join(spaceRoot, "dst")
	if err := os.MkdirAll(srcDir, 0o755); err != nil {
		t.Fatalf("failed to create src dir: %v", err)
	}
	if err := os.MkdirAll(dstDir, 0o755); err != nil {
		t.Fatalf("failed to create dst dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "a.txt"), []byte("12345"), 0o644); err != nil {
		t.Fatalf("failed to create src file: %v", err)
	}

	quota := int64(5)
	store := &fakeQuotaSpaceStore{
		spacesByID: map[int64]*space.Space{
			1: {
				ID:         1,
				SpaceName:  "Quota",
				SpacePath:  spaceRoot,
				QuotaBytes: &quota,
			},
		},
	}

	handler := NewHandler(space.NewService(store), nil, &allowAllSpaceAccessService{})

	payload := map[string]interface{}{
		"sources": []string{"src/a.txt"},
		"destination": map[string]interface{}{
			"spaceId": 1,
			"path":    "dst",
		},
	}
	body, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("failed to marshal payload: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/spaces/1/files/copy", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req = withClaims(req, "tester")

	rec := httptest.NewRecorder()
	webErr := handler.handleFileCopy(rec, req, 1)
	if webErr != nil {
		t.Fatalf("unexpected web error: %+v", webErr)
	}

	resp := decodeTransferResponse(t, rec)
	if len(resp.Succeeded) != 0 {
		t.Fatalf("expected no success, got %v", resp.Succeeded)
	}
	if len(resp.Failed) != 1 {
		t.Fatalf("expected one failed item, got %+v", resp.Failed)
	}
	if resp.Failed[0].Code != fileConflictCodeQuotaExceeded {
		t.Fatalf("expected failed code %q, got %+v", fileConflictCodeQuotaExceeded, resp.Failed[0])
	}

	if _, err := os.Stat(filepath.Join(dstDir, "a.txt")); !os.IsNotExist(err) {
		t.Fatalf("copied file should not exist when quota exceeded, err=%v", err)
	}
}

func TestQuotaService_ReservationsPreventConcurrentOversubscription(t *testing.T) {
	spaceRoot := t.TempDir()
	quota := int64(5)
	store := &fakeQuotaSpaceStore{
		spacesByID: map[int64]*space.Space{
			1: {
				ID:         1,
				SpaceName:  "Quota",
				SpacePath:  spaceRoot,
				QuotaBytes: &quota,
			},
		},
	}

	quotaService := space.NewQuotaService(space.NewService(store))

	if _, err := quotaService.AcquireWriteReservation(context.Background(), 1, "upload-1", 4); err != nil {
		t.Fatalf("expected first reservation to succeed, got %v", err)
	}
	if reserved := quotaService.ReservedBytes(1); reserved != 4 {
		t.Fatalf("expected 4 reserved bytes, got %d", reserved)
	}

	if _, err := quotaService.AcquireWriteReservation(context.Background(), 1, "upload-2", 2); err == nil {
		t.Fatal("expected second reservation to fail")
	}

	quotaService.ReleaseWriteReservation("upload-1")
	if reserved := quotaService.ReservedBytes(1); reserved != 0 {
		t.Fatalf("expected reservations to be released, got %d", reserved)
	}

	if _, err := quotaService.AcquireWriteReservation(context.Background(), 1, "upload-2", 2); err != nil {
		t.Fatalf("expected reservation after release to succeed, got %v", err)
	}
}

func TestHandleFileUpload_ReleasesReservationAfterStreamFailure(t *testing.T) {
	spaceRoot := t.TempDir()
	quota := int64(64)
	store := &fakeQuotaSpaceStore{
		spacesByID: map[int64]*space.Space{
			1: {
				ID:         1,
				SpaceName:  "Quota",
				SpacePath:  spaceRoot,
				QuotaBytes: &quota,
			},
		},
	}

	handler := NewHandler(space.NewService(store), nil, nil)
	req := newFailingUploadRequest(t, "broken.bin", "1234567890", 5)
	rec := httptest.NewRecorder()

	webErr := handler.handleFileUpload(rec, req, 1)
	if webErr == nil {
		t.Fatal("expected upload failure")
	}

	if reserved := handler.quotaService.ReservedBytes(1); reserved != 0 {
		t.Fatalf("expected upload reservation to be released, got %d", reserved)
	}
}

func quotaTransfer(t *testing.T, h *Handler, action string, destinationID int64, destination, policy string, sources ...string) transferResponsePayload {
	t.Helper()
	req := newJSONRequestWithClaims(t, http.MethodPost, "/api/spaces/1/files/"+action, map[string]any{
		"sources": sources, "conflictPolicy": policy,
		"destination": map[string]any{"spaceId": destinationID, "path": destination},
	})
	rec := httptest.NewRecorder()
	if err := h.handleSpaceFiles(rec, req, 1, action); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("%s: HTTP %d, %v", action, rec.Code, err)
	}
	return decodeTransferResponse(t, rec)
}

func newTransferQuotaSpaces(t *testing.T) (*Handler, string, string) {
	t.Helper()
	source, destination := t.TempDir(), t.TempDir()
	limit := int64(10)
	store := &fakeQuotaSpaceStore{spacesByID: map[int64]*space.Space{
		1: {ID: 1, SpaceName: "source", SpacePath: source},
		2: {ID: 2, SpaceName: "destination", SpacePath: destination, QuotaBytes: &limit},
	}}
	return NewHandler(space.NewService(store), nil, &allowAllSpaceAccessService{}), source, destination
}

func TestBatchTransferQuota(t *testing.T) {
	for _, action := range []string{"copy", "move"} {
		t.Run(action, func(t *testing.T) {
			h, source, destination := newTransferQuotaSpaces(t)
			for _, name := range []string{"a", "b"} {
				if err := os.WriteFile(filepath.Join(source, name), []byte("123456"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			result := quotaTransfer(t, h, action, 2, "", "", "a", "b")
			if len(result.Succeeded) != 1 || result.Succeeded[0] != "a" || len(result.Failed) != 1 || result.Failed[0].Path != "b" || result.Failed[0].Code != fileConflictCodeQuotaExceeded {
				t.Fatalf("unexpected batch result: %+v", result)
			}
			if _, err := os.Stat(filepath.Join(destination, "b")); !os.IsNotExist(err) {
				t.Fatalf("rejected destination: %v", err)
			}
			if data, err := os.ReadFile(filepath.Join(source, "b")); err != nil || string(data) != "123456" {
				t.Fatalf("rejected source: %q, %v", data, err)
			}
			if data, err := os.ReadFile(filepath.Join(destination, "a")); err != nil || string(data) != "123456" {
				t.Fatalf("committed file: %q, %v", data, err)
			}
			usage, err := h.quotaService.GetSpaceUsage(t.Context(), 2)
			if err != nil || usage.UsedBytes != 6 || h.quotaService.ReservedBytes(2) != 0 {
				t.Fatalf("after batch: usage=%+v error=%v", usage, err)
			}
			// Overwriting the first file needs only its four-byte growth.
			if err := os.WriteFile(filepath.Join(source, "a"), []byte("0123456789"), 0600); err != nil {
				t.Fatal(err)
			}
			result = quotaTransfer(t, h, action, 2, "", "overwrite", "a")
			if len(result.Succeeded) != 1 {
				t.Fatalf("overwrite at limit: %+v", result)
			}
			if data, err := os.ReadFile(filepath.Join(destination, "a")); err != nil || string(data) != "0123456789" {
				t.Fatalf("overwritten file: %q, %v", data, err)
			}
		})
	}
}

func TestTransferRespectsUploadReservation(t *testing.T) {
	f := newSessionFixture(t)
	f.h.accountService = &allowAllSpaceAccessService{}
	if err := os.Mkdir(filepath.Join(f.files, "dest"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(f.files, "seed"), []byte("1234"), 0600); err != nil {
		t.Fatal(err)
	}
	id := f.request("POST", "", `{"filename":"incoming","size":6}`, -1, 1, 1, 200).ID
	blocked := quotaTransfer(t, f.h, "copy", 1, "dest", "", "seed")
	if len(blocked.Failed) != 1 || blocked.Failed[0].Code != fileConflictCodeQuotaExceeded || f.h.quotaService.ReservedBytes(1) != 6 {
		t.Fatalf("reserved capacity: %+v", blocked)
	}
	moved := quotaTransfer(t, f.h, "move", 1, "dest", "", "seed")
	if len(moved.Succeeded) != 1 {
		t.Fatalf("same-space move: %+v", moved)
	}
	f.request("DELETE", "?id="+id, "", -1, 1, 1, 204)
	f.assertClean()
	retry := quotaTransfer(t, f.h, "copy", 1, "", "", "dest/seed")
	if len(retry.Succeeded) != 1 {
		t.Fatalf("retry after cancel: %+v", retry)
	}
	skipped := quotaTransfer(t, f.h, "copy", 1, "", "skip", "dest/seed")
	if len(skipped.Skipped) != 1 {
		t.Fatalf("skip: %+v", skipped)
	}
	f.assertClean()
}

func TestConcurrentTransferQuota(t *testing.T) {
	h, source, destination := newTransferQuotaSpaces(t)
	start := make(chan struct{})
	results := make(chan transferResponsePayload, 2)
	var workers sync.WaitGroup
	for _, action := range []string{"copy", "move"} {
		if err := os.WriteFile(filepath.Join(source, action), []byte("123456"), 0600); err != nil {
			t.Fatal(err)
		}
		workers.Go(func() {
			<-start
			results <- quotaTransfer(t, h, action, 2, "", "", action)
		})
	}
	close(start)
	workers.Wait()
	close(results)
	var succeeded, rejected int
	for result := range results {
		succeeded += len(result.Succeeded)
		for _, failure := range result.Failed {
			if failure.Code != fileConflictCodeQuotaExceeded {
				t.Fatalf("unexpected failure: %+v", failure)
			}
			rejected++
		}
	}
	entries, err := os.ReadDir(destination)
	if err != nil || len(entries) != 1 || succeeded != 1 || rejected != 1 || h.quotaService.ReservedBytes(2) != 0 {
		t.Fatalf("entries=%v success=%d rejected=%d err=%v", entries, succeeded, rejected, err)
	}
}

func TestUploadPublicationCountsOtherReservations(t *testing.T) {
	f := newSessionFixture(t)
	id := f.request("POST", "", `{"filename":"incoming","size":6}`, -1, 1, 1, 200).ID
	upload := newUploadRequest(t, "multipart", "12345", map[string]string{"size": ""})
	if err := f.h.handleFileUpload(httptest.NewRecorder(), upload, 1); err == nil || err.Code != http.StatusInsufficientStorage {
		t.Fatalf("unknown-size upload: %v", err)
	}
	if _, err := os.Stat(filepath.Join(f.files, "multipart")); !os.IsNotExist(err) {
		t.Fatalf("rejected multipart file: %v", err)
	}
	upload = newUploadRequest(t, "multipart", "1234", nil)
	if err := f.h.handleFileUpload(httptest.NewRecorder(), upload, 1); err != nil {
		t.Fatal(err)
	}
	query := "?id=" + id
	f.request("PATCH", query, "123456", 0, 1, 1, 200)
	for range 2 {
		if result := f.request("POST", query, "", -1, 1, 1, 200); result.Status != "uploaded" {
			t.Fatalf("session publication: %+v", result)
		}
	}
	f.assertClean()
	usage, err := f.h.quotaService.GetSpaceUsage(t.Context(), 1)
	if err != nil || usage.UsedBytes != 10 {
		t.Fatalf("final usage=%+v err=%v", usage, err)
	}
}
