package handler

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"strings"

	"taeu.kr/cohesion/internal/account"
	"taeu.kr/cohesion/internal/auth"
	"taeu.kr/cohesion/internal/libraryindex"
	"taeu.kr/cohesion/internal/platform/web"
	"taeu.kr/cohesion/internal/protocolfs"
	"taeu.kr/cohesion/internal/space"
)

func (h *Handler) handleFavorites(w http.ResponseWriter, r *http.Request) *web.Error {
	w.Header().Set("Cache-Control", "private, no-store")
	claims, ok := auth.ClaimsFromContext(r.Context())
	if !ok || claims.UserID <= 0 {
		return &web.Error{Code: 401, Message: "Unauthorized"}
	}
	if h.libraryIndex == nil {
		return &web.Error{Code: 503, Message: "Library index unavailable"}
	}
	switch r.Method {
	case http.MethodGet:
		return h.listFavorites(w, r, claims)
	case http.MethodPut, http.MethodDelete:
		return h.changeFavorite(w, r, claims)
	default:
		w.Header().Set("Allow", "GET, PUT, DELETE")
		return &web.Error{Code: 405, Message: "Method not allowed"}
	}
}

func validFavoritePath(relative string) bool {
	return relative == "" || fs.ValidPath(relative) && !strings.Contains("/"+relative, "/.")
}

func favoriteInfo(spaceRoot, relative string) (os.FileInfo, error) {
	target, err := protocolfs.Resolve(spaceRoot, relative)
	if err != nil {
		return nil, err
	}
	defer target.Dir.Close()
	return target.Stat()
}

func (h *Handler) listFavorites(w http.ResponseWriter, r *http.Request, claims *auth.Claims) *web.Error {
	ctx := r.Context()
	spaces, webErr := h.readableLibrarySpaces(ctx, claims.Username)
	if webErr != nil {
		return webErr
	}
	allowed := make(map[int64]*space.Space, len(spaces))
	for _, sp := range spaces {
		allowed[sp.ID] = sp
	}
	pins, err := h.libraryIndex.Favorites(ctx, claims.UserID, librarySpaceIDs(spaces))
	if err != nil {
		return &web.Error{Code: 500, Message: "Failed to read favorites", Err: err}
	}
	online := make(map[int64]bool)
	items := make([]fileSearchResult, 0, len(pins))
	for _, pin := range pins {
		if !validFavoritePath(pin.Path) {
			continue
		}
		sp := allowed[pin.SpaceID]
		if _, checked := online[sp.ID]; !checked {
			online[sp.ID] = h.libraryIndex.FavoriteRootAvailable(ctx, sp.ID, sp.SpacePath) == nil
		}
		if !online[sp.ID] {
			continue
		}
		info, err := favoriteInfo(sp.SpacePath, pin.Path)
		if errors.Is(err, fs.ErrNotExist) || err == nil && info.IsDir() != pin.IsDir {
			if err := h.forgetMissingFavorite(ctx, claims.UserID, sp, pin); err != nil {
				return &web.Error{Code: 500, Message: "Failed to update favorites", Err: err}
			}
			continue
		}
		if err != nil {
			continue
		}
		name, parent := path.Base(pin.Path), path.Dir(pin.Path)
		if pin.Path == "" {
			name = sp.SpaceName
		}
		if parent == "." {
			parent = ""
		}
		items = append(items, fileSearchResult{SpaceID: sp.ID, SpaceName: sp.SpaceName, Path: pin.Path, Name: name, ParentPath: parent, IsDir: info.IsDir(), Size: info.Size(), ModTime: info.ModTime()})
	}
	return writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// A move may have renamed the file before rewriting its pin. Recheck under the
// space mutation lock before clearing an externally removed favorite.
func (h *Handler) forgetMissingFavorite(ctx context.Context, userID int64, sp *space.Space, pin libraryindex.Favorite) error {
	unlock := h.lockTransferSpaces(sp.ID, sp.ID)
	defer unlock()
	if err := h.libraryIndex.FavoriteRootAvailable(ctx, sp.ID, sp.SpacePath); err != nil {
		return nil
	}
	info, err := favoriteInfo(sp.SpacePath, pin.Path)
	if errors.Is(err, fs.ErrNotExist) || err == nil && info.IsDir() != pin.IsDir {
		return h.libraryIndex.ForgetStaleFavorite(ctx, userID, pin)
	}
	return nil
}

func (h *Handler) changeFavorite(w http.ResponseWriter, r *http.Request, claims *auth.Claims) *web.Error {
	var request struct {
		SpaceID int64   `json:"spaceId"`
		Path    *string `json:"path"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil || decoder.Decode(new(any)) != io.EOF || request.SpaceID <= 0 || request.Path == nil {
		return &web.Error{Code: 400, Message: "Expected a space and path"}
	}
	rel := *request.Path
	if !validFavoritePath(rel) {
		return &web.Error{Code: 403, Message: "Access denied: invalid path"}
	}
	if webErr := h.ensureSpacePermission(r, request.SpaceID, account.PermissionRead); webErr != nil {
		return webErr
	}
	ctx := r.Context()
	unlock := h.lockTransferSpaces(request.SpaceID, request.SpaceID)
	defer unlock()
	sp, webErr := h.getSpace(r, request.SpaceID)
	if webErr != nil {
		return webErr
	}
	var err error
	if r.Method == http.MethodPut {
		if err = h.libraryIndex.FavoriteRootAvailable(ctx, sp.ID, sp.SpacePath); err != nil {
			return storageAccessWebError(err, "Space not found", "Failed to open space")
		}
		info, statErr := favoriteInfo(sp.SpacePath, rel)
		if statErr != nil {
			return storageAccessWebError(statErr, "File or folder not found", "Failed to inspect favorite")
		}
		err = h.libraryIndex.PinFavorite(ctx, claims.UserID, sp.ID, protocolfs.FavoritePath(sp.SpacePath, rel), info.IsDir())
	} else {
		err = h.libraryIndex.UnpinFavorite(ctx, claims.UserID, sp.ID, protocolfs.FavoritePath(sp.SpacePath, rel))
	}
	if err != nil {
		return &web.Error{Code: 500, Message: "Failed to update favorites", Err: err}
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
