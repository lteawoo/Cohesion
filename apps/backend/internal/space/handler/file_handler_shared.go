package handler

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/rs/zerolog/log"
	"taeu.kr/cohesion/internal/account"
	"taeu.kr/cohesion/internal/audit"
	"taeu.kr/cohesion/internal/auth"
	"taeu.kr/cohesion/internal/browse"
	"taeu.kr/cohesion/internal/platform/web"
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
	spaceTrashDirectoryName = ".cohesion_trash"
)

func resolveAbsPath(spacePath, relativePath string) (string, error) {
	abs := filepath.Join(spacePath, relativePath)
	if !isPathWithinSpace(abs, spacePath) {
		return "", fmt.Errorf("path traversal detected")
	}
	return abs, nil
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
		var quotaErr *space.QuotaExceededError
		if errors.As(err, &quotaErr) {
			return &web.Error{Code: http.StatusInsufficientStorage, Message: "Space quota exceeded", Err: err}
		}
		return &web.Error{Code: http.StatusInternalServerError, Message: "Failed to evaluate space quota", Err: err}
	}
	return nil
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

func trashStorageRelativePath(spacePath string, storageAbsPath string) (string, error) {
	relative, err := filepath.Rel(spacePath, storageAbsPath)
	if err != nil {
		return "", err
	}
	relative = filepath.ToSlash(relative)
	if strings.HasPrefix(relative, "../") || relative == ".." {
		return "", fmt.Errorf("trash path is outside of space")
	}
	return relative, nil
}

func generateTrashStoragePath(spacePath string, baseName string) (string, string, error) {
	trashDir := filepath.Join(spacePath, spaceTrashDirectoryName)
	if !isPathWithinSpace(trashDir, spacePath) {
		return "", "", fmt.Errorf("trash directory is outside of space")
	}
	dir, err := spaceTree(spacePath).openDir(trashDir, true)
	if err != nil {
		return "", "", err
	}

	defer dir.Close()
	safeBaseName := strings.TrimSpace(filepath.Base(baseName))
	if safeBaseName == "" || safeBaseName == "." || safeBaseName == "/" {
		safeBaseName = "item"
	}

	randomBytes := make([]byte, 4)
	if _, err := rand.Read(randomBytes); err != nil {
		return "", "", err
	}
	suffix := hex.EncodeToString(randomBytes)
	candidateName := fmt.Sprintf("%d-%s-%s", time.Now().UnixNano(), suffix, safeBaseName)
	storageAbsPath := filepath.Join(trashDir, candidateName)
	storageRelPath, err := trashStorageRelativePath(spacePath, storageAbsPath)
	if err != nil {
		return "", "", err
	}
	return storageRelPath, storageAbsPath, nil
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

	unlock := h.lockTransferSpaces(spaceData.ID, spaceData.ID)
	defer unlock()
	if h.quotaService.HasUploadStageWithin(absPath) {
		return nil, errActiveWrite
	}
	fileInfo, err := spaceTree(spaceData.SpacePath).stat(absPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, errors.New("File or directory not found")
		}
		if browse.IsPermissionError(err) {
			return nil, errors.New("Permission denied")
		}
		return nil, errors.New("Failed to access file")
	}

	storageRelativePath, storageAbsPath, err := generateTrashStoragePath(spaceData.SpacePath, fileInfo.Name())
	if err != nil {
		if browse.IsPermissionError(err) {
			return nil, errors.New("Permission denied")
		}
		return nil, errors.New("Failed to allocate trash storage path")
	}

	if err := renameBetween(spaceTree(spaceData.SpacePath), absPath, spaceTree(spaceData.SpacePath), storageAbsPath, false); err != nil {
		if browse.IsPermissionError(err) {
			return nil, errors.New("Permission denied")
		}
		return nil, errors.New("Failed to move item into trash")
	}

	itemSize := fileInfo.Size()
	if fileInfo.IsDir() {
		itemSize = 0
	}

	item, err := h.trashService.CreateTrashItem(r.Context(), &space.CreateTrashItemRequest{
		SpaceID:      spaceData.ID,
		OriginalPath: normalizedPath,
		StoragePath:  storageRelativePath,
		ItemName:     fileInfo.Name(),
		IsDir:        fileInfo.IsDir(),
		ItemSize:     itemSize,
		DeletedBy:    username,
	})
	if err != nil {
		if rollbackErr := renameBetween(spaceTree(spaceData.SpacePath), storageAbsPath, spaceTree(spaceData.SpacePath), absPath, false); rollbackErr != nil {
			return nil, errors.New("Failed to create trash metadata")
		}
		return nil, errors.New("Failed to create trash metadata")
	}

	return item, nil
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

func (h *Handler) getSpace(r *http.Request, spaceID int64) (*space.Space, *web.Error) {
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

	auditAction, ok := auth.DeniedAuditActionForSpaceFileAction(action)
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
