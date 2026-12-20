package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"taeu.kr/cohesion/internal/auth"
	"taeu.kr/cohesion/internal/platform/web"
	"taeu.kr/cohesion/internal/space"
)

const (
	defaultSearchResultLimit = 80
	maxSearchResultLimit     = 400
)

type fileSearchResult struct {
	SpaceID    int64     `json:"spaceId"`
	SpaceName  string    `json:"spaceName"`
	Name       string    `json:"name"`
	Path       string    `json:"path"`
	ParentPath string    `json:"parentPath"`
	IsDir      bool      `json:"isDir"`
	Size       int64     `json:"size"`
	ModTime    time.Time `json:"modTime"`
}

type fileSearchResponse struct {
	NextCursor       string             `json:"nextCursor,omitempty"`
	ReadableSpaceIDs []int64            `json:"readableSpaceIds"`
	Items            []fileSearchResult `json:"items"`
	Limit            int                `json:"limit"`
	HasMore          bool               `json:"hasMore"`
}

func (h *Handler) handleSearchFiles(w http.ResponseWriter, r *http.Request) *web.Error {
	if r.Method != http.MethodGet {
		return &web.Error{
			Code:    http.StatusMethodNotAllowed,
			Message: "Method not allowed",
		}
	}

	claims, ok := auth.ClaimsFromContext(r.Context())
	if !ok {
		return &web.Error{
			Code:    http.StatusUnauthorized,
			Message: "Unauthorized",
		}
	}

	query := strings.TrimSpace(r.URL.Query().Get("q"))
	limit, parseErr := parseSearchLimit(r.URL.Query().Get("limit"))
	if parseErr != nil {
		return &web.Error{
			Code:    http.StatusBadRequest,
			Message: parseErr.Error(),
			Err:     parseErr,
		}
	}
	if query == "" {
		return writeSearchResponse(w, fileSearchResponse{
			Items:   []fileSearchResult{},
			Limit:   limit,
			HasMore: false,
		})
	}

	readableSpaces, accessErr := h.readableLibrarySpaces(r.Context(), claims.Username)
	if accessErr != nil {
		return accessErr
	}
	o, err := parseSearchOptions(r.URL.Query(), query)
	if err != nil {
		return &web.Error{Code: 400, Message: err.Error()}
	}
	if o.SpaceID != 0 {
		readableSpaces = slices.DeleteFunc(readableSpaces, func(s *space.Space) bool { return s.ID != o.SpaceID })
	}
	ids := librarySpaceIDs(readableSpaces)
	var rows []space.SearchIndexResult
	if h.searchIndexer != nil {
		rows, err = h.searchIndexer.SearchPage(r.Context(), ids, o, limit+1)
	} else {
		rows, err = walkSearchPage(r.Context(), readableSpaces, o, limit+1)
	}
	if err != nil {
		return &web.Error{Code: 500, Message: "Failed to search files", Err: err}
	}
	response := fileSearchResponse{Items: make([]fileSearchResult, 0, min(limit, len(rows))), Limit: limit, HasMore: len(rows) > limit, ReadableSpaceIDs: ids}
	if response.HasMore {
		rows = rows[:limit]
		response.NextCursor = nextSearchCursor(o, rows[limit-1])
	}
	for _, item := range rows {
		response.Items = append(response.Items, fileSearchResult(item))
	}
	return writeSearchResponse(w, response)
}

func parseSearchLimit(raw string) (int, error) {
	if strings.TrimSpace(raw) == "" {
		return defaultSearchResultLimit, nil
	}

	parsed, err := strconv.Atoi(raw)
	if err != nil || parsed <= 0 {
		return 0, errors.New("limit must be a positive integer")
	}
	if parsed > maxSearchResultLimit {
		return maxSearchResultLimit, nil
	}
	return parsed, nil
}

func writeSearchResponse(w http.ResponseWriter, response fileSearchResponse) *web.Error {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	if err := json.NewEncoder(w).Encode(response); err != nil {
		return &web.Error{
			Code:    http.StatusInternalServerError,
			Message: "Failed to encode response",
			Err:     err,
		}
	}
	return nil
}

func walkSearchPage(ctx context.Context, spaces []*space.Space, o space.SearchOptions, limit int) ([]space.SearchIndexResult, error) {
	results := make([]space.SearchIndexResult, 0, limit)
	trim := func() {
		slices.SortFunc(results, func(a, b space.SearchIndexResult) int { return o.Compare(o.Position(a), o.Position(b)) })
		results = results[:min(len(results), limit)]
	}
	for _, spaceData := range spaces {
		err := filepath.WalkDir(spaceData.SpacePath, func(currentPath string, entry os.DirEntry, walkErr error) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			if walkErr != nil {
				if os.IsPermission(walkErr) {
					if entry != nil && entry.IsDir() {
						return filepath.SkipDir
					}
					return nil
				}
				return walkErr
			}
			if entry == nil {
				return nil
			}

			if currentPath == spaceData.SpacePath {
				return nil
			}

			// 숨김 파일/폴더는 검색 대상에서 제외합니다.
			if strings.HasPrefix(entry.Name(), ".") {
				if entry.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}

			relativePath, relErr := filepath.Rel(spaceData.SpacePath, currentPath)
			if relErr != nil {
				return relErr
			}

			relativePath = filepath.ToSlash(relativePath)
			if !isSearchHit(o.Query, entry.Name()) {
				return nil
			}

			info, infoErr := entry.Info()
			if infoErr != nil {
				return nil
			}

			parentPath := filepath.ToSlash(filepath.Dir(relativePath))
			if parentPath == "." {
				parentPath = ""
			}

			row := space.SearchIndexResult{
				SpaceID: spaceData.ID, SpaceName: spaceData.SpaceName, Name: entry.Name(), Path: relativePath,
				ParentPath: parentPath, IsDir: entry.IsDir(), Size: info.Size(), ModTime: info.ModTime(),
			}
			if o.Matches(row) {
				results = append(results, row)
				if len(results) >= 2*limit {
					trim()
				}
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	trim()
	return results, nil
}

func isSearchHit(queryLower, name string) bool {
	nameLower := strings.ToLower(name)
	return strings.Contains(nameLower, queryLower)
}
