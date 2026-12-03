package handler

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/rs/zerolog/log"
	"taeu.kr/cohesion/internal/audit"
	"taeu.kr/cohesion/internal/platform/fsops"
	"taeu.kr/cohesion/internal/platform/web"
	"taeu.kr/cohesion/internal/space"
	store "taeu.kr/cohesion/internal/space/store"
)

func (r *TransferRuntime) lockSession(id string) func() {
	lock := &r.sessionLocks[id[0]%byte(len(r.sessionLocks))]
	lock.Lock()
	return lock.Unlock
}

func (h *Handler) completeUploadSession(w http.ResponseWriter, r *http.Request, u *store.UploadSession, link *store.FileRequest) *web.Error {
	if u.Offset != u.Size {
		return &web.Error{Code: 409, Message: "Upload is incomplete"}
	}
	data, e := h.getSpace(r, u.SpaceID)
	if e != nil {
		return e
	}
	currentRoot, err := filepath.Abs(data.SpacePath)
	if err != nil || currentRoot != u.Root {
		return &web.Error{Code: 409, Message: "Upload destination changed"}
	}
	unlock := h.lockTransferSpaces(u.SpaceID, u.SpaceID)
	defer unlock()
	// Different space IDs can point at the same directory. Serialize name
	// selection and publication across those aliases, too.
	rt := h.transferRuntime
	rt.publishMu.Lock()
	defer rt.publishMu.Unlock()
	dir, err := openUploadDir(u)
	if err != nil {
		return storageOperationWebError(err, "Cannot access upload directory")
	}
	defer dir.Close()
	if link != nil {
		id, err := fsops.DirectoryID(dir)
		if err != nil || id != link.FolderID {
			return fileRequestUnavailable()
		}
	}
	ctx := r.Context()
	h.invalidateQuotaForSpaces(u.SpaceID)
	if u.Destination == "" {
		if policy := r.URL.Query().Get("conflictPolicy"); u.RequestID == 0 && policy != "" {
			u.Policy = policy
		}
		plan, e := h.sessionUploadPlan(ctx, u, dir)
		if e != nil {
			return e
		}
		u.Destination = plan.resultFileName
		if plan.skip {
			return h.finishUploadResponse(w, r, u, "skipped")
		}
		if e := h.reserveSession(ctx, u, plan); e != nil {
			return e
		}
		if err := rt.store.SaveSession(ctx, u); err != nil {
			return uploadIOError(err)
		}
	}
	temp := uploadStagePrefix + u.ID
	rt.quota.TrackUploadStage(filepath.Join(dir.Name(), temp))
	if !u.PublishReady {
		if err := copyForPublication(dir, temp, u); err != nil {
			return storageOperationWebError(err, "Cannot prepare uploaded file")
		}
		u.PublishReady = true
		if err := rt.store.SaveSession(ctx, u); err != nil {
			return uploadIOError(err)
		}
	}
	if u.RequestID != 0 {
		// Copying can be slow. Serialize only the final authorization and publish with closure.
		rt.requestPublishMu.Lock()
		defer rt.requestPublishMu.Unlock()
		if _, e := h.activeFileRequest(r); e != nil {
			return e
		}
		existing, err := dir.Lstat(u.Destination)
		staged, stageErr := dir.Lstat(temp)
		if errors.Is(stageErr, os.ErrNotExist) && matchesPublishedFile(dir, u) {
			rt.quota.ReleaseWriteReservation(u.ID)
			return h.finishUploadResponse(w, r, u, "uploaded")
		}
		if stageErr != nil {
			return uploadIOError(stageErr)
		}
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return uploadIOError(err)
		}
		if existing == nil || !os.SameFile(existing, staged) {
			// Linking in the destination directory atomically refuses to replace another writer's file.
			err = rt.quota.PublishWrite(ctx, u.SpaceID, u.Size, u.ID, func() error {
				return dir.Link(temp, u.Destination)
			})
			if errors.Is(err, space.ErrCheckWriteQuota) {
				return writeQuotaWebError(err)
			}
			if errors.Is(err, os.ErrExist) {
				u.Destination = ""
				u.PublishReady = false
				if err := rt.store.SaveSession(ctx, u); err != nil {
					return uploadIOError(err)
				}
				if err := dir.Remove(temp); err != nil {
					return uploadIOError(err)
				}
				rt.quota.ForgetUploadStage(filepath.Join(dir.Name(), temp))
				return &web.Error{Code: 409, Message: "Retry submission"}
			}
			if err != nil {
				return storageOperationWebError(err, "Destination cannot publish this submission")
			}
		} else {
			rt.quota.ReleaseWriteReservation(u.ID)
		}
		return h.finishUploadResponse(w, r, u, "uploaded")
	}
	if _, err := dir.Lstat(temp); errors.Is(err, os.ErrNotExist) {
		// The process may have stopped after rename and before the completion receipt.
		if !matchesPublishedFile(dir, u) {
			return &web.Error{Code: 409, Message: "Published file changed"}
		}
		rt.quota.ReleaseWriteReservation(u.ID)
	} else if err != nil {
		return uploadIOError(err)
	} else {
		existing, err := dir.Lstat(u.Destination)
		if err == nil && u.Policy != "overwrite" {
			// Re-evaluate the chosen name/policy on the next complete request.
			u.Destination = ""
			u.PublishReady = false
			if err := dir.Remove(temp); err != nil {
				return uploadIOError(err)
			}
			rt.quota.ForgetUploadStage(filepath.Join(dir.Name(), temp))
			if err := rt.store.SaveSession(ctx, u); err != nil {
				return uploadIOError(err)
			}
			return &web.Error{Code: 409, Message: "File already exists"}
		} else if err != nil && !errors.Is(err, os.ErrNotExist) {
			return uploadIOError(err)
		}
		var existingBytes int64
		if existing != nil {
			existingBytes = existing.Size()
		}
		err = rt.quota.PublishWrite(ctx, u.SpaceID, u.Size-existingBytes, u.ID, func() error {
			if u.Policy == "overwrite" {
				return dir.Rename(temp, u.Destination)
			}
			return renameChild(dir, temp, dir, u.Destination)
		})
		if errors.Is(err, space.ErrCheckWriteQuota) {
			return writeQuotaWebError(err)
		}
		if errors.Is(err, os.ErrExist) {
			return &web.Error{Code: 409, Message: "File already exists"}
		}
		if err != nil {
			return storageOperationWebError(err, "Cannot publish uploaded file")
		}
	}
	return h.finishUploadResponse(w, r, u, "uploaded")
}

func copyForPublication(dir *os.Root, temp string, u *store.UploadSession) error {
	source, err := os.Open(u.Stage)
	if err != nil {
		return err
	}
	defer source.Close()
	// Only a previous interrupted preparation can own this session-specific name.
	if err := dir.Remove(temp); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	f, err := dir.OpenFile(temp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0666)
	if err != nil {
		return err
	}
	defer f.Close()
	written, err := io.Copy(f, source)
	if err != nil {
		return err
	}
	if written != u.Size {
		return fmt.Errorf("unexpected staged size")
	}
	if err := f.Sync(); err != nil {
		return err
	}
	return f.Close()
}

func matchesPublishedFile(dir *os.Root, u *store.UploadSession) bool {
	info, err := dir.Lstat(u.Destination)
	if err != nil || !info.Mode().IsRegular() || info.Size() != u.Size {
		return false
	}
	dest, err := dir.Open(u.Destination)
	if err != nil {
		return false
	}
	defer dest.Close()
	src, err := os.Open(u.Stage)
	if err != nil {
		return false
	}
	defer src.Close()
	a, b := sha256.New(), sha256.New()
	if _, err = io.Copy(a, src); err != nil {
		return false
	}
	if _, err = io.Copy(b, dest); err != nil {
		return false
	}
	return string(a.Sum(nil)) == string(b.Sum(nil))
}

func (h *Handler) finishUploadResponse(w http.ResponseWriter, r *http.Request, u *store.UploadSession, status string) *web.Error {
	if err := h.transferRuntime.closeUploadSession(r.Context(), u, status); err != nil {
		return uploadIOError(err)
	}
	result := audit.ResultSuccess
	if status == "skipped" {
		result = audit.ResultPartial
	} else {
		h.invalidateQuotaForSpaces(u.SpaceID)
		if h.libraryIndex != nil {
			h.libraryIndex.NotifyPath(u.SpaceID, filepath.ToSlash(filepath.Join(u.Path, u.Destination)))
		} else {
			h.markSearchIndexDirty(r.Context(), u.SpaceID, "upload")
		}
	}
	h.recordSpaceAudit(r, audit.Event{Action: "file.upload", Result: result, Target: filepath.ToSlash(filepath.Join(u.Path, u.Destination)), Metadata: map[string]any{"status": status, "size": u.Size}}, u.SpaceID)
	if u.RequestID != 0 {
		return sendUploadResponse(w, uploadSessionResponse{Status: status, Offset: u.Offset})
	}
	return sendUploadResponse(w, uploadSessionResponse{ID: u.ID, Status: status, Filename: u.Destination, Offset: u.Offset})
}

func (rt *TransferRuntime) closeUploadSession(ctx context.Context, u *store.UploadSession, status string) error {
	// A disconnected destination volume may need another cleanup pass. Stop
	// accepting chunks and release the reservation before waiting for it.
	if status == "" {
		if u.Expires != 0 {
			u.Expires = 0
			if err := rt.store.SaveSession(ctx, u); err != nil {
				return err
			}
		}
		rt.quota.ReleaseWriteReservation(u.ID)
	}
	if u.Destination != "" && status != "skipped" {
		dir, err := openUploadDir(u)
		if err != nil {
			return err
		}
		defer dir.Close()
		temp := uploadStagePrefix + u.ID
		if u.RequestID != 0 && u.PublishReady {
			staged, stageErr := dir.Lstat(temp)
			dest, destErr := dir.Lstat(u.Destination)
			if stageErr == nil && destErr == nil && os.SameFile(staged, dest) {
				status = "uploaded"
			}
		}
		if err = dir.Remove(temp); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if status == "" && u.PublishReady && errors.Is(err, os.ErrNotExist) && matchesPublishedFile(dir, u) {
			status = "uploaded"
		}
		rt.quota.ForgetUploadStage(filepath.Join(dir.Name(), temp))
	}
	if err := rt.store.CloseSession(ctx, u, status, sessionExpiry()); err != nil {
		return err
	}
	rt.quota.ReleaseWriteReservation(u.ID)
	if err := removeUploadStage(u.Stage); err == nil {
		rt.forgetUploadStage(u.Stage)
	}
	return nil
}

func (rt *TransferRuntime) restoreUploadSessions(ctx context.Context) error {
	if err := rt.store.RestoreSessionReservations(ctx, rt.quota.RestoreWriteReservation); err != nil {
		return err
	}
	ids, err := rt.store.SessionIDs(ctx, math.MaxInt64)
	if err != nil {
		return err
	}
	for _, id := range ids {
		u, err := rt.store.Session(ctx, id)
		if err != nil {
			return err
		}
		rt.quota.TrackUploadStage(u.Stage)
		if u.Destination != "" {
			if dir, err := openUploadDir(u); err == nil {
				rt.quota.TrackUploadStage(filepath.Join(dir.Name(), uploadStagePrefix+id))
				dir.Close()
			}
		}
	}
	return rt.expireUploadSessions(ctx)
}

func (rt *TransferRuntime) expireUploadSessions(ctx context.Context) error {
	now := time.Now().Unix()
	ids, err := rt.store.SessionIDs(ctx, now)
	if err != nil {
		return err
	}
	inactive, err := rt.store.InactiveRequestUploads(ctx, now)
	if err != nil {
		return err
	}
	retired := make(map[string]bool, len(inactive))
	for _, id := range inactive {
		retired[id] = true
	}
	for _, id := range append(ids, inactive...) {
		unlock := rt.lockSession(id)
		u, err := rt.store.Session(ctx, id)
		if err == nil && (u.Expires <= now || retired[id]) {
			err = rt.closeUploadSession(ctx, u, "")
		}
		unlock()
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			log.Warn().Err(err).Msg("failed to clean up expired upload session")
		}
	}
	if err := rt.expireFileRequests(ctx, now, 0); err != nil {
		return err
	}
	if err := rt.store.DeleteInactiveFileRequests(ctx, now); err != nil {
		return err
	}
	return rt.store.ExpireReceipts(ctx, now)
}
