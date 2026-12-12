package webdav

import (
	"context"
	"fmt"
	"testing"
	"testing/synctest"
	"time"

	"golang.org/x/net/webdav"

	"taeu.kr/cohesion/internal/space"
)

type renameStore struct {
	space.Storer
	id int64
}

func (s *renameStore) GetByName(_ context.Context, name string) (*space.Space, error) {
	return &space.Space{ID: s.id, SpaceName: name}, nil
}
func (s *renameStore) Delete(context.Context, int64) error { s.id++; return nil }

func TestLockSystemLifetime(t *testing.T) {
	store := &renameStore{id: 1}
	spaces := space.NewService(store)
	svc := NewService(spaces, nil)
	for i := range 1000 {
		if _, err := svc.GetWebDAVHandler(t.Context(), fmt.Sprint(i)); err != nil {
			t.Fatal(err)
		}
	}
	if n := len(svc.lockSystems); n != 1 {
		t.Errorf("lock systems after rename = %d", n)
	}
	original := svc.lockSystems[1]
	if err := spaces.DeleteSpace(t.Context(), 1); err != nil {
		t.Fatal(err)
	}
	if n := len(svc.lockSystems); n != 0 {
		t.Errorf("lock systems after deletion = %d", n)
	}
	if _, err := svc.GetWebDAVHandler(t.Context(), "999"); err != nil {
		t.Fatal(err)
	}
	if svc.lockSystems[2] == nil || svc.lockSystems[2] == original {
		t.Fatal("replacement space inherited a lock system")
	}
}

func TestRecreatedSpaceRejectsPreviousToken(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		spaces := space.NewService(&renameStore{id: 1})
		svc := NewService(spaces, nil)
		lock := func() (webdav.LockSystem, string) {
			_, ls, err := svc.lookup(t.Context(), "Share")
			if err != nil {
				t.Fatal(err)
			}
			token, err := ls.Create(time.Now(), webdav.LockDetails{Root: "/file", Duration: time.Minute})
			if err != nil {
				t.Fatal(err)
			}
			return ls, token
		}
		_, old := lock()
		if err := spaces.DeleteSpace(t.Context(), 1); err != nil {
			t.Fatal(err)
		}
		current, token := lock()
		if err := current.Unlock(time.Now(), old); err != webdav.ErrNoSuchLock {
			t.Errorf("old token unlock: %v", err)
		}
		if err := current.Unlock(time.Now(), token); err != nil {
			t.Errorf("current token unlock: %v", err)
		}
	})
}
