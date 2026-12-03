package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"taeu.kr/cohesion/internal/account"
	"taeu.kr/cohesion/internal/space"
	"testing"
)

func (s *fakeSpaceAccessService) AccessibleSpaceIDs(ctx context.Context, name string, ids []int64, perm account.Permission) (map[int64]bool, error) {
	return testAccessibleSpaces(s, ctx, name, ids, perm)
}

func (s *fakeSearchSpaceAccessService) AccessibleSpaceIDs(ctx context.Context, name string, ids []int64, perm account.Permission) (map[int64]bool, error) {
	return testAccessibleSpaces(s, ctx, name, ids, perm)
}

func (s *allowAllSpaceAccessService) AccessibleSpaceIDs(ctx context.Context, name string, ids []int64, perm account.Permission) (map[int64]bool, error) {
	return testAccessibleSpaces(s, ctx, name, ids, perm)
}

func testAccessibleSpaces(s SpaceAccessService, ctx context.Context, name string, ids []int64, perm account.Permission) (map[int64]bool, error) {
	allowed := make(map[int64]bool)
	for _, id := range ids {
		ok, err := s.CanAccessSpaceByID(ctx, name, id, perm)
		if err != nil {
			return nil, err
		}
		allowed[id] = ok
	}
	return allowed, nil
}

func TestActivityLimitsSpaceIDsBeforeReadingWork(t *testing.T) {
	sp := space.NewService(&fakeSearchSpaceStore{spaces: []*space.Space{
		{ID: 1, SpaceName: "public", SpacePath: t.TempDir()},
		{ID: 2, SpaceName: "private", SpacePath: t.TempDir()},
		{ID: 3, SpaceName: "internal", SpacePath: t.TempDir()},
	}})
	internal, _ := sp.GetAllSpaces(t.Context())
	sp.SetInternalStorageRoots(internal[2].SpacePath)
	h := NewHandler(sp, nil, &fakeSearchSpaceAccessService{allowedBySpace: map[int64]bool{1: true, 3: true}})
	spaces, err := h.readableLibrarySpaces(t.Context(), "reader")
	if err != nil || len(spaces) != 1 || spaces[0].ID != 1 {
		t.Fatalf("visible spaces %v, error %v", spaces, err)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/library/activity", nil)
	rec := httptest.NewRecorder()
	if err := h.handleLibraryActivity(rec, req); err == nil || err.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous response %v", err)
	}
	if rec.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatal("activity response must not be cached")
	}
}
