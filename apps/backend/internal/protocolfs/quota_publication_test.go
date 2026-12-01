package protocolfs

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"taeu.kr/cohesion/internal/platform/database"
	"taeu.kr/cohesion/internal/space"
	store "taeu.kr/cohesion/internal/space/store"
)

type publicationIndexGate struct {
	entered chan struct{}
	resume  chan struct{}
}

func (g publicationIndexGate) MarkSpaceDirty(context.Context, int64) error {
	close(g.entered)
	<-g.resume
	return nil
}

func TestPublicationKeepsExactFitAvailable(t *testing.T) {
	ctx := t.Context()
	db, err := sql.Open("sqlite3", filepath.Join(t.TempDir(), "quota.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	directory := t.TempDir()
	root, err := os.OpenRoot(directory)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()

	spaces := space.NewService(store.NewStore(db))
	limit := int64(2)
	sp, err := spaces.CreateSpace(ctx, &space.CreateSpaceRequest{SpaceName: "Exact", SpacePath: directory, QuotaBytes: &limit})
	if err != nil {
		t.Fatal(err)
	}
	quota := space.NewQuotaService(spaces)
	writes := NewWrites(quota, nil)
	open := func(name string, index Index) *WriteFile {
		t.Helper()
		entry := &Entry{Path: &Path{Dir: root, Name: name}, Space: sp, service: spaces, writes: writes, index: index}
		file, err := entry.OpenWrite(ctx, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0600)
		if err != nil {
			t.Fatal(err)
		}
		return file
	}

	gate := publicationIndexGate{entered: make(chan struct{}), resume: make(chan struct{})}
	first := open("first.bin", gate)
	second := open("second.bin", nil)
	defer second.Close()
	if _, err := first.Write([]byte("a")); err != nil {
		t.Fatal(err)
	}

	closed := make(chan error, 1)
	go func() { closed <- first.Close() }()
	select {
	case <-gate.entered:
	case <-time.After(5 * time.Second):
		close(gate.resume)
		t.Fatal("publication did not reach the search index")
	}
	// The first writer is still closing while the second requests its last byte.
	usage, usageErr := quota.GetSpaceUsage(ctx, sp.ID)
	reserved := quota.ReservedBytes(sp.ID)
	_, writeErr := second.Write([]byte("b"))
	close(gate.resume)
	if err := <-closed; err != nil {
		t.Fatal(err)
	}
	if usageErr != nil || usage.UsedBytes != 1 || reserved != 0 || writeErr != nil {
		t.Fatalf("at publication: usage=%+v, usage error=%v, reserved=%d, next write error=%v", usage, usageErr, reserved, writeErr)
	}
	if err := second.Close(); err != nil {
		t.Fatal(err)
	}

	third := open("third.bin", nil)
	defer third.Close()
	var quotaErr *space.QuotaExceededError
	if _, err := third.Write([]byte("c")); !errors.As(err, &quotaErr) {
		t.Fatalf("third write error = %v; want quota exceeded", err)
	}
	for name, expected := range map[string]string{"first.bin": "a", "second.bin": "b"} {
		got, err := os.ReadFile(filepath.Join(directory, name))
		if err != nil || string(got) != expected {
			t.Errorf("%s = %q, %v; want %q", name, got, err, expected)
		}
	}
	if _, err := root.Stat("third.bin"); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("stat of rejected file = %v; want file not found", err)
	}
	usage, usageErr = quota.GetSpaceUsage(ctx, sp.ID)
	if usageErr != nil || usage.UsedBytes != limit || quota.ReservedBytes(sp.ID) != 0 {
		t.Errorf("after closing: usage=%+v, usage error=%v, reserved=%d", usage, usageErr, quota.ReservedBytes(sp.ID))
	}
}
