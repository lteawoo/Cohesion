package handler

import (
	"encoding/json"
	"io"
	"math"
	"net/http"
	"strconv"

	"github.com/rs/zerolog/log"

	"taeu.kr/cohesion/internal/account"
	"taeu.kr/cohesion/internal/auth"
	"taeu.kr/cohesion/internal/libraryindex"
	"taeu.kr/cohesion/internal/platform/web"
	"taeu.kr/cohesion/internal/protocolfs"
)

// A viewer may stay mounted while another tab signs in with a different
// account. Never save that viewer's delayed updates under the new session.
func (h *Handler) progressRequest(w http.ResponseWriter, r *http.Request, method string, body any, limit int64) (*auth.Claims, *web.Error) {
	claims, webErr := recentRequest(w, r, method)
	if webErr != nil {
		return nil, webErr
	}
	if id := r.Header.Get("X-Cohesion-Account"); id != "" && id != strconv.FormatInt(claims.UserID, 10) {
		return nil, &web.Error{Code: 403, Message: "Account changed"}
	}
	if h.libraryIndex == nil {
		return nil, &web.Error{Code: 503, Message: "Library index unavailable"}
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(body); err != nil || decoder.Decode(new(any)) != io.EOF {
		return nil, &web.Error{Code: 400, Message: "Invalid progress request"}
	}
	return claims, nil
}

func (h *Handler) handleQueryProgress(w http.ResponseWriter, r *http.Request) *web.Error {
	var req struct {
		Files  []libraryindex.ProgressFile `json:"files"`
		Viewer bool                        `json:"viewer"`
	}
	claims, webErr := h.progressRequest(w, r, http.MethodPost, &req, 1<<20)
	if webErr != nil {
		return webErr
	}
	if req.Viewer && len(req.Files) != 1 {
		return &web.Error{Code: 400, Message: "Expected one viewer file"}
	}
	if req.Files == nil || len(req.Files) > 100 {
		return &web.Error{Code: 400, Message: "Expected at most 100 files"}
	}
	spaces, webErr := h.readableLibrarySpaces(r.Context(), claims.Username)
	if webErr != nil {
		return webErr
	}
	roots := make(map[int64]string, len(spaces))
	for _, sp := range spaces {
		roots[sp.ID] = sp.SpacePath
	}
	files := req.Files[:0]
	seen := make(map[libraryindex.ProgressFile]bool, len(req.Files))
	for _, f := range req.Files {
		if _, ok := roots[f.SpaceID]; ok && f.Path != "" && validFavoritePath(f.Path) && !seen[f] {
			seen[f] = true
			files = append(files, f)
		}
	}
	records, err := h.libraryIndex.ProgressFor(r.Context(), claims.UserID, files)
	if err != nil {
		return &web.Error{Code: 500, Message: "Failed to read progress", Err: err}
	}
	byFile := make(map[libraryindex.ProgressFile][]libraryindex.FileProgress, len(records))
	for _, p := range records {
		byFile[p.ProgressFile] = append(byFile[p.ProgressFile], p)
	}
	// Viewer requests contain one file. Keep the response opaque and never
	// log paths, raw filesystem errors or file identifiers.
	unavailable := func(id int64, reason string) {
		if req.Viewer && r.Context().Err() == nil {
			log.Warn().Int64("space_id", id).Str("reason", reason).Msg("viewer progress unavailable")
		}
	}
	if req.Viewer && len(files) == 0 {
		unavailable(req.Files[0].SpaceID, "space_or_path_unavailable")
	}
	online := make(map[int64]bool)
	result := struct {
		Items    []libraryindex.FileProgress `json:"items"`
		Revision string                      `json:"revision,omitempty"`
	}{Items: make([]libraryindex.FileProgress, 0, len(records))}
	for _, file := range files {
		saved := byFile[file]
		if len(saved) == 0 && !req.Viewer {
			continue
		}
		root := roots[file.SpaceID]
		if _, checked := online[file.SpaceID]; !checked {
			online[file.SpaceID] = h.libraryIndex.FavoriteRootAvailable(r.Context(), file.SpaceID, root) == nil
		}
		if !online[file.SpaceID] {
			unavailable(file.SpaceID, "root_unavailable")
			continue
		}
		source, err := libraryindex.InspectProgressSource(root, file.Path)
		if err != nil {
			unavailable(file.SpaceID, "source_unavailable")
			continue
		}
		if !file.Matches(source) {
			unavailable(file.SpaceID, "metadata_mismatch")
			continue
		}
		if req.Viewer {
			result.Revision = source.Revision()
		}
		for _, p := range saved {
			if p.MatchesSource(root, source) {
				result.Items = append(result.Items, p)
				break
			}
		}
	}
	return writeJSON(w, http.StatusOK, result)
}

func validProgressPosition(kind string, position, total float64) bool {
	if position < 0 || total < position {
		return false
	}
	switch kind {
	case "video":
		return true
	case "page":
		return math.Trunc(position) == position && math.Trunc(total) == total
	default:
		return false
	}
}

func (h *Handler) handleSaveProgress(w http.ResponseWriter, r *http.Request) *web.Error {
	var req struct {
		libraryindex.ProgressFile
		Kind     string   `json:"kind"`
		Revision string   `json:"revision"`
		Position *float64 `json:"position"`
		Total    float64  `json:"total"`
	}
	claims, webErr := h.progressRequest(w, r, http.MethodPut, &req, 32<<10)
	if webErr != nil {
		return webErr
	}
	if req.SpaceID <= 0 || req.Size < 0 || req.ModTime == "" || req.Path == "" || req.Revision == "" || req.Position == nil || !validProgressPosition(req.Kind, *req.Position, req.Total) {
		return &web.Error{Code: 400, Message: "Invalid file progress"}
	}
	if !validFavoritePath(req.Path) {
		return &web.Error{Code: 403, Message: "Access denied: invalid path"}
	}
	if webErr := h.ensureSpacePermission(r, req.SpaceID, account.PermissionRead); webErr != nil {
		return webErr
	}
	unlock := h.lockTransferSpaces(req.SpaceID, req.SpaceID)
	defer unlock()
	sp, webErr := h.getSpace(r, req.SpaceID)
	if webErr != nil {
		return webErr
	}
	if err := h.libraryIndex.FavoriteRootAvailable(r.Context(), sp.ID, sp.SpacePath); err != nil {
		return storageAccessWebError(err, "Space not found", "Failed to open space")
	}
	info, err := libraryindex.InspectProgressSource(sp.SpacePath, req.Path)
	if err != nil {
		return storageAccessWebError(err, "File not found", "Failed to inspect file")
	}
	if !req.Matches(info) || req.Revision != info.Revision() {
		return &web.Error{Code: 409, Message: "File changed"}
	}
	p := libraryindex.FileProgress{ProgressFile: req.ProgressFile, Kind: req.Kind, Position: *req.Position, Total: req.Total}
	p.Path = protocolfs.FavoritePath(sp.SpacePath, req.Path)
	if err = h.libraryIndex.SaveProgress(r.Context(), claims.UserID, p, info); err != nil {
		return &web.Error{Code: 500, Message: "Failed to save progress", Err: err}
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
