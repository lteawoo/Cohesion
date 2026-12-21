package handler

import (
	"context"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"

	"taeu.kr/cohesion/internal/auth"
	"taeu.kr/cohesion/internal/browse"
	"taeu.kr/cohesion/internal/space"
)

type countedListing struct{ reads atomic.Int32 }

func (s *countedListing) ListSpaceDirectory(context.Context, string, string, bool) ([]browse.FileInfo, error) {
	s.reads.Add(1)
	return []browse.FileInfo{{Name: "a"}}, nil
}

func TestConcurrentBrowseResponses(t *testing.T) {
	root := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		store := &fakeTransferSpaceStore{spacesByID: map[int64]*space.Space{1: {ID: 1, SpacePath: root}}}
		counter := new(countedListing)
		h := NewHandler(space.NewService(store), counter, nil)
		fetch := func(base string) *httptest.ResponseRecorder {
			req := httptest.NewRequest("GET", "/api/spaces/1/browse", nil)
			req = req.WithContext(auth.WithClaims(req.Context(), &auth.Claims{UserID: 3}))
			req.Header.Set(listingHeader, base)
			rec := httptest.NewRecorder()
			if err := h.handleSpaceBrowse(rec, req, 1); err != nil {
				t.Errorf("browse: %v", err)
			}
			return rec
		}
		token := fetch("start").Header().Get(listingHeader)
		if token == "" {
			t.Fatal("missing token")
		}
		counter.reads.Store(0)
		results := make(chan *httptest.ResponseRecorder, 8)
		for i := range 8 {
			base := "start"
			if i == 0 {
				base = token
			}
			go func() { results <- fetch(base) }()
		}
		seen := map[string]bool{}
		deltas := 0
		for range 8 {
			rec := <-results
			next := rec.Header().Get(listingHeader)
			if next == "" || seen[next] {
				t.Fatal("missing or shared token")
			}
			seen[next] = true
			if strings.Contains(rec.Body.String(), token) {
				deltas++
			} else if !strings.HasPrefix(rec.Body.String(), "[") {
				t.Fatal("expected array")
			}
		}
		t.Logf("8 requests, %d directory reads, %d deltas", counter.reads.Load(), deltas)
		if counter.reads.Load() != 1 || deltas != 1 {
			t.Fatal("expected a single read with independent responses")
		}
	})
}
