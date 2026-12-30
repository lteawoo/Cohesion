package handler

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/rs/zerolog/log"
	"taeu.kr/cohesion/internal/account"
	"taeu.kr/cohesion/internal/audit"
	"taeu.kr/cohesion/internal/auth"
	"taeu.kr/cohesion/internal/browse"
	"taeu.kr/cohesion/internal/platform/web"
	"taeu.kr/cohesion/internal/protocolfs"
	"taeu.kr/cohesion/internal/space"
)

type uploadConflictPolicy string

const (
	uploadConflictPolicyOverwrite uploadConflictPolicy = "overwrite"
	uploadConflictPolicyRename    uploadConflictPolicy = "rename"
	uploadConflictPolicySkip      uploadConflictPolicy = "skip"
)

const (
	fileConflictCodeDestinationExists       = "destination_exists"
	fileConflictCodeSameDestination         = "same_destination"
	fileConflictCodeDestinationTypeMismatch = "destination_type_mismatch"
	fileConflictCodeQuotaExceeded           = "quota_exceeded"
)

const (
	spaceTrashDirectoryName = space.TrashDirectoryName
)

func resolveAbsPath(spacePath, relativePath string) (string, error) {
	abs := filepath.Join(spacePath, relativePath)
	if !isPathWithinSpace(abs, spacePath) {
		return "", fmt.Errorf("path traversal detected")
	}
	return abs, nil
}

func (h *Handler) checkDownloadStorage(path string) *web.Error {
	overlap, err := h.spaceService.OverlapsDownloadStorage(path)
	if err != nil {
		return storageAccessWebError(err, "File not found", "Failed to access file")
	}
	if overlap {
		return &web.Error{Code: http.StatusForbidden, Message: "Access denied: invalid path"}
	}
	return nil
}

func (h *Handler) resolveDownloadPath(root, relativePath string) (string, *web.Error) {
	if err := ensurePathOutsideTrash(relativePath); err != nil {
		return "", &web.Error{Code: http.StatusForbidden, Message: "Access denied: invalid path", Err: err}
	}
	path, err := resolveAbsPath(root, relativePath)
	if err != nil {
		return "", &web.Error{Code: http.StatusForbidden, Message: "Access denied: invalid path", Err: err}
	}
	return path, h.checkDownloadStorage(path)
}

func resolveUploadConflictPolicy(raw string, overwriteLegacy bool) (uploadConflictPolicy, bool, error) {
	normalized := strings.ToLower(strings.TrimSpace(raw))
	if normalized == "" {
		if overwriteLegacy {
			return uploadConflictPolicyOverwrite, true, nil
		}
		return "", false, nil
	}

	policy := uploadConflictPolicy(normalized)
	switch policy {
	case uploadConflictPolicyOverwrite, uploadConflictPolicyRename, uploadConflictPolicySkip:
		return policy, true, nil
	default:
		return "", false, fmt.Errorf("invalid conflict policy: %s", raw)
	}
}

func numberedUploadName(base string, index int) string {
	ext := filepath.Ext(base)
	if ext == base {
		ext = ""
	}
	return fmt.Sprintf("%s (%d)%s", strings.TrimSuffix(base, ext), index, ext)
}

func resolveUploadRenamePath(tree spaceTree, destPath string) (string, string, error) {
	dir, base, err := tree.parent(destPath)
	if err != nil {
		return "", "", err
	}
	defer dir.Close()
	name, err := unusedNumberedName(dir, base)
	if err != nil {
		return "", "", err
	}
	return filepath.Join(filepath.Dir(destPath), name), name, nil
}

func unusedNumberedName(dir *os.Root, base string) (string, error) {
	for i := 1; ; i++ {
		name := numberedUploadName(base, i)
		_, err := dir.Lstat(name)
		if os.IsNotExist(err) {
			return name, nil
		}
		if err != nil {
			return "", err
		}
	}
}

func normalizeRelativePath(path string) string {
	if path == "" {
		return ""
	}
	cleaned := filepath.ToSlash(filepath.Clean(path))
	cleaned = strings.TrimPrefix(cleaned, "./")
	cleaned = strings.TrimPrefix(cleaned, "/")
	if cleaned == "." {
		return ""
	}
	return cleaned
}

func isPrivateFileName(name string) bool {
	return strings.EqualFold(name, spaceTrashDirectoryName) || strings.HasPrefix(strings.ToLower(name), uploadStagePrefix)
}

func containsTrashDirectorySegment(relativePath string) bool {
	normalized := normalizeRelativePath(relativePath)
	if normalized == "" {
		return false
	}

	segments := strings.Split(normalized, "/")
	for _, segment := range segments {
		if isPrivateFileName(segment) {
			return true
		}
	}
	return false
}

func ensurePathOutsideTrash(relativePath string) error {
	if containsTrashDirectorySegment(relativePath) {
		return fmt.Errorf("access denied: trash path is reserved")
	}
	return nil
}

func ensureNameIsNotTrashDirectory(name string) error {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return nil
	}
	if isPrivateFileName(filepath.Base(trimmed)) {
		return fmt.Errorf("trash directory name is reserved")
	}
	return nil
}

func storageAccessWebError(err error, notFoundMessage string, fallbackMessage string) *web.Error {
	if err == nil {
		return nil
	}
	if os.IsNotExist(err) && strings.TrimSpace(notFoundMessage) != "" {
		return &web.Error{Code: http.StatusNotFound, Message: notFoundMessage, Err: err}
	}
	if browse.IsPermissionError(err) {
		return &web.Error{Code: http.StatusForbidden, Message: "Permission denied", Err: err}
	}
	return &web.Error{Code: http.StatusInternalServerError, Message: fallbackMessage, Err: err}
}

func storageOperationWebError(err error, fallbackMessage string) *web.Error {
	if err == nil {
		return nil
	}
	if browse.IsPermissionError(err) {
		return &web.Error{Code: http.StatusForbidden, Message: "Permission denied", Err: err}
	}
	return &web.Error{Code: http.StatusInternalServerError, Message: fallbackMessage, Err: err}
}

func safeFilesystemReason(base string, err error) string {
	trimmedBase := strings.TrimSpace(base)
	if err == nil {
		return trimmedBase
	}
	switch {
	case browse.IsPermissionError(err):
		return fmt.Sprintf("%s: permission denied", trimmedBase)
	case os.IsNotExist(err):
		return fmt.Sprintf("%s: path not found", trimmedBase)
	default:
		return trimmedBase
	}
}

func (h *Handler) ensureSpaceQuotaForWrite(ctx context.Context, spaceID int64, deltaBytes int64, reservationID string) *web.Error {
	if h.quotaService == nil {
		return nil
	}

	if err := h.quotaService.EnsureCanWrite(ctx, spaceID, deltaBytes, reservationID); err != nil {
		return writeQuotaWebError(err)
	}
	return nil
}

func writeQuotaWebError(err error) *web.Error {
	var quotaErr *space.QuotaExceededError
	if errors.As(err, &quotaErr) {
		return &web.Error{Code: http.StatusInsufficientStorage, Message: "Space quota exceeded", Err: err}
	}
	return &web.Error{Code: http.StatusInternalServerError, Message: "Failed to evaluate space quota", Err: err}
}

func (h *Handler) invalidateQuotaForSpaces(spaceIDs ...int64) {
	if h.quotaService == nil || len(spaceIDs) == 0 {
		return
	}

	seen := make(map[int64]struct{}, len(spaceIDs))
	unique := make([]int64, 0, len(spaceIDs))
	for _, spaceID := range spaceIDs {
		if spaceID == 0 {
			continue
		}
		if _, ok := seen[spaceID]; ok {
			continue
		}
		seen[spaceID] = struct{}{}
		unique = append(unique, spaceID)
	}

	switch len(unique) {
	case 0:
		return
	case 1:
		h.quotaService.Invalidate(unique[0])
	default:
		h.quotaService.InvalidateMany(unique...)
	}
}

func quotaFailureReason(err error) string {
	if err == nil {
		return "Space quota exceeded"
	}
	var quotaErr *space.QuotaExceededError
	if errors.As(err, &quotaErr) {
		return fmt.Sprintf("Space quota exceeded (used=%d, quota=%d)", quotaErr.UsedBytes, quotaErr.QuotaBytes)
	}
	return "Space quota exceeded"
}

func claimsUsernameFromRequest(r *http.Request) (string, *web.Error) {
	claims, ok := auth.ClaimsFromContext(r.Context())
	if !ok {
		return "", &web.Error{Code: http.StatusUnauthorized, Message: "Unauthorized"}
	}
	return claims.Username, nil
}

func (h *Handler) ensureTrashService() *web.Error {
	if h.trashService == nil {
		return &web.Error{Code: http.StatusInternalServerError, Message: "Trash service is unavailable"}
	}
	return nil
}

func (h *Handler) softDeletePath(r *http.Request, spaceData *space.Space, relPath string) (*space.TrashItem, error) {
	unlock := h.lockTransferSpaces(spaceData.ID, spaceData.ID)
	defer unlock()
	return h.softDeleteLocked(r, spaceData, relPath, nil)
}

func (h *Handler) softDeleteLocked(r *http.Request, spaceData *space.Space, relPath string, expected os.FileInfo) (*space.TrashItem, error) {
	if h.trashService == nil {
		return nil, errors.New("Trash service is unavailable")
	}

	username, webErr := claimsUsernameFromRequest(r)
	if webErr != nil {
		return nil, errors.New(webErr.Message)
	}

	normalizedPath := normalizeRelativePath(relPath)
	if normalizedPath == "" {
		return nil, fmt.Errorf("path is required")
	}
	if err := ensurePathOutsideTrash(normalizedPath); err != nil {
		return nil, err
	}

	absPath, err := resolveAbsPath(spaceData.SpacePath, normalizedPath)
	if err != nil {
		return nil, fmt.Errorf("access denied: invalid path")
	}

	if h.quotaService.HasUploadStageWithin(absPath) {
		return nil, errActiveWrite
	}
	parent, _, err := spaceTree(spaceData.SpacePath).parent(absPath)
	original := protocolfs.FavoritePath(spaceData.SpacePath, normalizedPath)
	var item *space.TrashItem
	if err == nil {
		defer parent.Close()
		if expected != nil {
			item, err = h.trashService.MoveReviewedFile(r.Context(), spaceData, parent, normalizedPath, username, expected)
		} else {
			item, err = h.trashService.MoveToTrash(r.Context(), spaceData, parent, normalizedPath, username, space.TrashRecursive)
		}
	}
	if item != nil {
		protocolfs.LibraryPathsRemoved(r.Context(), h.searchIndexer, spaceData.ID, original)
		h.notifyFileChange(spaceData, absPath)
		h.invalidateQuotaForSpaces(spaceData.ID)
	}
	if err != nil {
		if item != nil && h.libraryIndex == nil {
			h.markSearchIndexDirty(r.Context(), spaceData.ID, "delete")
		}
		if errors.Is(err, os.ErrNotExist) {
			return nil, errors.New("File or directory not found")
		}
		if browse.IsPermissionError(err) {
			return nil, errors.New("Permission denied")
		}
		log.Warn().Err(err).Int64("space_id", spaceData.ID).Msg("could not move item to trash")
		return nil, errors.New("Failed to move item into trash")
	}

	return item, nil
}

func (h *Handler) prepareLibraryMove(ctx context.Context, from *space.Space, source string, to *space.Space, destination string) func(bool) {
	sourceRel, srcErr := filepath.Rel(from.SpacePath, source)
	destRel, dstErr := filepath.Rel(to.SpacePath, destination)
	if srcErr != nil || dstErr != nil {
		return func(bool) {}
	}
	return protocolfs.PrepareLibraryMove(ctx, h.searchIndexer, from, filepath.ToSlash(sourceRel), to, filepath.ToSlash(destRel))
}

func (h *Handler) moveSpaceEntry(ctx context.Context, from *space.Space, source string, to *space.Space, destination string, overwrite bool) error {
	finishMove := h.prepareLibraryMove(ctx, from, source, to, destination)
	err := h.moveBetween(ctx, spaceTree(from.SpacePath), source, spaceTree(to.SpacePath), destination, overwrite)
	if err == nil || errors.Is(err, errMoveSourceRetained) {
		finishMove(err == nil)
	}
	return err
}

// notifyFileChange receives the actual destination selected after conflict handling.
func (h *Handler) notifyFileChange(sp *space.Space, paths ...string) {
	if h.libraryIndex == nil {
		return
	}
	for _, name := range paths {
		rel, err := filepath.Rel(sp.SpacePath, name)
		if err == nil {
			h.libraryIndex.NotifyPath(sp.ID, filepath.ToSlash(rel))
		}
	}
}

func (h *Handler) markSearchIndexDirty(ctx context.Context, spaceID int64, action string) {
	if h.searchIndexer == nil {
		return
	}

	ctx = context.WithoutCancel(ctx)
	var err error
	switch action {
	case "rename", "delete", "delete-multiple", "trash", "trash-restore", "trash-delete", "trash-empty", "create-folder", "upload":
		err = h.searchIndexer.MarkSpaceDirty(ctx, spaceID)
	case "move", "copy":
		err = h.searchIndexer.MarkAllDirty(ctx)
	default:
		return
	}
	if err != nil {
		log.Warn().Err(err).Int64("space_id", spaceID).Str("action", action).Msg("failed to mark search index dirty")
	}
}

func (h *Handler) lookupSpace(r *http.Request, spaceID int64) (*space.Space, *web.Error) {
	spaceData, err := h.spaceService.GetSpaceByID(r.Context(), spaceID)
	if err != nil {
		return nil, &web.Error{
			Code:    http.StatusNotFound,
			Message: fmt.Sprintf("Space not found: %v", err),
			Err:     err,
		}
	}
	return spaceData, nil
}

// File mutations and durable artifacts need a root that does not overlap
// internal storage. Path-scoped reads can check their selection instead.
func (h *Handler) getSpace(r *http.Request, spaceID int64) (*space.Space, *web.Error) {
	spaceData, webErr := h.lookupSpace(r, spaceID)
	if webErr != nil {
		return nil, webErr
	}
	if spaceData.SourceKind != "" {
		return nil, &web.Error{Code: 403, Message: "External storage is read-only"}
	}
	if webErr := h.checkDownloadStorage(spaceData.SpacePath); webErr != nil {
		return nil, webErr
	}
	return spaceData, nil
}

func (h *Handler) ensureSpacePermission(r *http.Request, spaceID int64, required account.Permission) *web.Error {
	claims, ok := auth.ClaimsFromContext(r.Context())
	if !ok {
		return &web.Error{Code: http.StatusUnauthorized, Message: "Unauthorized"}
	}

	allowed, err := h.accountService.CanAccessSpaceByID(r.Context(), claims.Username, spaceID, required)
	if err != nil {
		return &web.Error{Code: http.StatusInternalServerError, Message: "Failed to evaluate space access", Err: err}
	}
	if !allowed {
		return &web.Error{Code: http.StatusForbidden, Message: "Access denied: insufficient destination space permission"}
	}

	return nil
}

func (h *Handler) recordSpaceAudit(r *http.Request, event audit.Event, spaceID int64) {
	if h.auditRecorder == nil {
		return
	}
	if event.SpaceID == nil {
		event.SpaceID = &spaceID
	}
	if claims, ok := auth.ClaimsFromContext(r.Context()); ok {
		event.Actor = claims.Username
	}
	if event.RequestID == "" {
		event.RequestID = strings.TrimSpace(r.Header.Get("X-Request-Id"))
	}
	h.auditRecorder.RecordBestEffort(event)
}

func (h *Handler) recordDeniedFileActionAudit(r *http.Request, action string, spaceID int64, webErr *web.Error) *http.Request {
	if h.auditRecorder == nil || webErr == nil || auth.DeniedAuditRecorded(r.Context()) {
		return r
	}

	auditAction, ok := auth.DeniedAuditActionForSpaceFileRequest(action, r.Method)
	if !ok {
		return r
	}

	reason := "access_denied"
	code := "space.access_denied"
	switch webErr.Code {
	case http.StatusUnauthorized:
		reason = "unauthorized"
		code = "auth.unauthorized"
	case http.StatusForbidden:
		msg := strings.ToLower(strings.TrimSpace(webErr.Message))
		switch {
		case strings.Contains(msg, "invalid path"), strings.Contains(msg, "outside"), strings.Contains(msg, "reserved"):
			reason = "invalid_path"
			code = "space.invalid_path"
		case strings.Contains(msg, "permission denied"), strings.Contains(msg, "insufficient destination space permission"):
			reason = "permission_denied"
			code = "space.permission_denied"
		}
	}

	target := strings.TrimSpace(r.URL.Query().Get("path"))
	if target == "" {
		target = strings.TrimPrefix(strings.TrimSpace(r.URL.Path), "/api/spaces/")
	}
	if target == "" {
		target = fmt.Sprintf("space:%d", spaceID)
	}

	event := audit.Event{
		Action:    auditAction,
		Result:    audit.ResultDenied,
		Target:    target,
		RequestID: strings.TrimSpace(r.Header.Get("X-Request-Id")),
		SpaceID:   &spaceID,
		Metadata: map[string]any{
			"reason": reason,
			"code":   code,
			"status": webErr.Code,
		},
	}
	if claims, ok := auth.ClaimsFromContext(r.Context()); ok {
		event.Actor = claims.Username
	}

	h.auditRecorder.RecordBestEffort(event)
	return r.WithContext(auth.WithDeniedAuditRecorded(r.Context()))
}
