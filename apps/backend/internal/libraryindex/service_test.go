package libraryindex

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"taeu.kr/cohesion/internal/platform/database"
	"taeu.kr/cohesion/internal/platform/fsops"
)

type fixture struct {
	*Service
	dir string
	t   *testing.T
}

func setup(t *testing.T, render Renderer) fixture {
	t.Helper()
	db, err := sql.Open("sqlite3", filepath.Join(t.TempDir(), "test.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })
	if err = database.Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if _, err = db.Exec("INSERT INTO space(space_name,space_path) VALUES('test',?)", dir); err != nil {
		t.Fatal(err)
	}
	svc, err := New(db, render)
	if err != nil {
		t.Fatal(err)
	}
	return fixture{svc, dir, t}
}
func (f fixture) write(name, data string) os.FileInfo {
	f.t.Helper()
	p := filepath.Join(f.dir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(data), 0600); err != nil {
		f.t.Fatal(err)
	}
	v, err := os.Stat(p)
	if err != nil {
		f.t.Fatal(err)
	}
	return v
}
func (f fixture) scan() {
	f.t.Helper()
	if err := f.reconcile(f.t.Context()); err != nil {
		f.t.Fatal(err)
	}
}
func (f fixture) status() Status {
	f.t.Helper()
	v, err := f.Status(f.t.Context(), 1)
	if err != nil {
		f.t.Fatal(err)
	}
	return v
}
func TestCatalogJobsAndReadOnlyThumbnail(t *testing.T) {
	f := setup(t, func(_ context.Context, f *os.File) ([]byte, error) { return io.ReadAll(f) })
	a := f.write("folder/a.jpg", "a")
	b := f.write("folder/b.mkv", "b")
	_, state, err := f.Thumbnail(t.Context(), 1, "folder/a.jpg", a)
	if state != "pending" || err != nil || f.status().Pending != 0 {
		t.Fatal("GET enqueued an undiscovered photo", state, err)
	}
	f.write("code.ts", "code")
	f.write(".cohesion_trash/secret.mkv", "secret")
	f.scan()
	found, err := f.Search(t.Context(), []int64{1}, "mkv", 50)
	if err != nil || len(found) != 1 {
		t.Fatalf("search %v %v", found, err)
	}
	before := f.status()
	if before.Discovered != 4 || before.Pending != 2 {
		t.Fatalf("initial %+v", before)
	}
	_, state, err = f.Thumbnail(t.Context(), 1, "folder/a.jpg", a)
	if state != "queued" || err != nil {
		t.Fatal(state, err)
	}
	j, err := f.next(t.Context())
	if err != nil {
		t.Fatal(j, err)
	}
	if err = f.process(t.Context(), j); err != nil {
		t.Fatal(err)
	}
	info := a
	want := "a"
	if j.name == "folder/b.mkv" {
		info = b
		want = "b"
	}
	jpeg, state, err := f.Thumbnail(t.Context(), 1, j.name, info)
	if string(jpeg) != want || state != "ready" || err != nil {
		t.Fatal(string(jpeg), state, err)
	}
	f.Notify(1)
	f.scan()
	after := f.status()
	if after.Revision != before.Revision || after.Completed != 1 || after.Pending != 1 {
		t.Fatalf("duplicate scan %+v", after)
	}
	f.write(j.name, "replacement")
	f.NotifyPath(1, j.name)
	f.scan()
	after = f.status()
	if after.Revision <= before.Revision || after.Pending != 2 || after.Completed != 0 {
		t.Fatalf("replace %+v", after)
	}
	if err = os.RemoveAll(filepath.Join(f.dir, "folder")); err != nil {
		t.Fatal(err)
	}
	f.NotifyPath(1, "folder")
	f.scan()
	after = f.status()
	if after.Discovered != 1 || after.Pending != 0 || after.Completed != 0 {
		t.Fatalf("remove %+v", after)
	}
}
func TestOfflineVolumeKeepsCatalogAndQueueUntilRestored(t *testing.T) {
	f := setup(t, nil)
	f.write("original.mkv", "data")
	f.scan()
	before := f.status()
	held := filepath.Join(t.TempDir(), "held")
	if err := os.Rename(f.dir, held); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(f.dir, 0700); err != nil {
		t.Fatal(err)
	}
	svc, err := New(f.db, nil)
	if err != nil {
		t.Fatal(err)
	}
	f.Service = svc
	f.scan()
	offline := f.status()
	if !offline.Offline || offline.Pending != 1 || offline.Discovered != 1 || offline.Revision != before.Revision {
		t.Fatalf("offline %+v", offline)
	}
	got, err := f.Search(t.Context(), []int64{1}, "original", 10)
	if err != nil || len(got) != 0 {
		t.Fatal(got, err)
	}
	if err = os.Remove(f.dir); err != nil {
		t.Fatal(err)
	}
	if err = os.Rename(held, f.dir); err != nil {
		t.Fatal(err)
	}
	f.write("new.mkv", "file")
	f.NotifyPath(1, "new.mkv")
	f.scan()
	v := f.status()
	if v.Offline || v.Discovered != 2 || v.Pending != 2 {
		t.Fatalf("restored %+v", v)
	}
}
func TestRestartFailureRetryAndChangedSource(t *testing.T) {
	f := setup(t, nil)
	f.write("clip.mp4", "1")
	f.scan()
	if _, err := f.next(t.Context()); err != nil {
		t.Fatal(err)
	}
	svc, err := New(f.db, func(context.Context, *os.File) ([]byte, error) { return nil, ErrUnsupportedThumbnail })
	if err != nil {
		t.Fatal(err)
	}
	f.Service = svc
	j, err := f.next(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if err = f.process(t.Context(), j); err != nil {
		t.Fatal(err)
	}
	v := f.status()
	if v.Failed != 1 || len(v.Failures) != 1 || v.Failures[0].Reason != "thumbnailUnavailable" {
		t.Fatal(v)
	}
	if err = f.Retry(t.Context(), 1); err != nil {
		t.Fatal(err)
	}
	j, err = f.next(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	f.render = func(context.Context, *os.File) ([]byte, error) {
		f.write("clip.mp4", "changed")
		return []byte("stale"), nil
	}
	if err = f.process(t.Context(), j); err != nil {
		t.Fatal(err)
	}
	f.scan()
	v = f.status()
	if v.Completed != 0 || v.Pending != 1 || v.Failed != 0 {
		t.Fatal(v)
	}
}
func TestExternalChangeAndStop(t *testing.T) {
	f := setup(t, nil)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); f.Run(ctx) }()
	defer func() {
		cancel()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("Run did not stop")
		}
	}()
	eventually := func(test func() bool) {
		t.Helper()
		end := time.Now().Add(8 * time.Second)
		for !test() {
			if time.Now().After(end) {
				t.Fatal("change not observed")
			}
			time.Sleep(40 * time.Millisecond)
		}
	}
	eventually(func() bool {
		var count int
		_ = f.db.QueryRow("SELECT count(*) FROM file_search_index_state WHERE dirty=0").Scan(&count)
		return count == 1
	})
	f.write("movie.mkv", "external")
	eventually(func() bool { return f.status().Pending == 1 })
}

func TestRetryBackoffSurvivesRestartAndExhaustion(t *testing.T) {
	render := func(context.Context, *os.File) ([]byte, error) { return nil, errors.New("filesystem busy") }
	f := setup(t, render)
	info := f.write("photo.png", "png")
	f.scan()
	for attempt := 1; attempt <= 3; attempt++ {
		j, err := f.next(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if err = f.process(t.Context(), j); err != nil {
			t.Fatal(err)
		}
		var attempts int
		var due int64
		if err = f.db.QueryRow("SELECT attempts,next_attempt FROM library_thumbnails").Scan(&attempts, &due); err != nil {
			t.Fatal(err)
		}
		if attempts != attempt {
			t.Fatal(attempts)
		}
		if attempt < 3 && due <= time.Now().UnixMilli() {
			t.Fatal("missing retry delay")
		}
		f.Service, err = New(f.db, render)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = f.next(t.Context()); !errors.Is(err, sql.ErrNoRows) {
			t.Fatalf("immediate claim after restart: %v", err)
		}
		if attempt < 3 {
			if _, err = f.db.Exec("UPDATE library_thumbnails SET next_attempt=0"); err != nil {
				t.Fatal(err)
			}
		}
	}
	for range 3 {
		if _, state, err := f.Thumbnail(t.Context(), 1, "photo.png", info); err != nil || state != "failed" {
			t.Fatal(state, err)
		}
	}
	if f.status().Failed != 1 {
		t.Fatal(f.status())
	}
	if err := f.Retry(t.Context(), 1); err != nil {
		t.Fatal(err)
	}
	j, err := f.next(t.Context())
	if err != nil || j.attempts != 0 {
		t.Fatal(j, err)
	}
}

func TestStartupBackfillsCatalogedPhotos(t *testing.T) {
	f := setup(t, nil)
	info := f.write("existing.webp", "data")
	f.scan()
	// v0.19 had a search row for the photo, but no derived thumbnail.
	if _, err := f.db.Exec("DELETE FROM library_thumbnails WHERE path='existing.webp'"); err != nil {
		t.Fatal(err)
	}
	restarted, err := New(f.db, nil)
	if err != nil {
		t.Fatal(err)
	}
	f.Service = restarted
	if _, state, err := f.Thumbnail(t.Context(), 1, "existing.webp", info); err != nil || state != "pending" {
		t.Fatal(state, err)
	}
	f.scan()
	if _, state, err := f.Thumbnail(t.Context(), 1, "existing.webp", info); err != nil || state != "queued" {
		t.Fatal(state, err)
	}
}

func TestWatchedCollectionCanMoveToTrash(t *testing.T) {
	f := setup(t, nil)
	f.write("collection/deep/seed.txt", "seed")
	base, err := os.OpenRoot(f.dir)
	if err != nil {
		t.Fatal(err)
	}
	defer base.Close()
	if err = base.Mkdir(".trash", 0700); err != nil {
		t.Fatal(err)
	}
	trash, err := base.OpenRoot(".trash")
	if err != nil {
		t.Fatal(err)
	}
	defer trash.Close()

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); f.Run(ctx) }()
	defer func() { cancel(); <-done }()
	awaitCatalog := func(name string, expected int) {
		t.Helper()
		deadline := time.Now().Add(8 * time.Second)
		for {
			var count int
			err := f.db.QueryRow("SELECT count(*) FROM file_search_index WHERE space_id=1 AND path=?", name).Scan(&count)
			if err == nil && count == expected {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("catalog %q: got %d; want %d (error %v)", name, count, expected, err)
			}
			time.Sleep(25 * time.Millisecond)
		}
	}
	awaitCatalog("collection/deep/seed.txt", 1)
	// The initial walk has visited all descendants. Verify recursive external
	// change delivery and use the same rooted rename as WebDAV DELETE.
	f.write("collection/deep/한글.txt", "created after watcher installation")
	awaitCatalog("collection/deep/한글.txt", 1)
	if err := fsops.RenameRootNoReplace(base, "collection", trash, "collection"); err != nil {
		t.Fatal(err)
	}
	awaitCatalog("collection/deep/seed.txt", 0)
}
