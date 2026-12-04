package libraryindex

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"os"
	"reflect"
	"testing"
)

func TestReadyPreviewsDoesNotScheduleOrReorderFiles(t *testing.T) {
	f := setup(t, nil)
	_, err := f.db.Exec("INSERT INTO library_thumbnails(space_id,path,folder,version,state,jpeg) VALUES (1,'cover.jpg','','v1','ready',X'01'),(1,'clip.mkv','','v2','queued',NULL),(1,'.hidden','','v3','ready',X'02')")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		got, err := f.ReadyPreviews(t.Context(), 1, []string{"cover.jpg", "not-indexed.mp4", "clip.mkv", ".hidden", "../other"})
		if err != nil || !reflect.DeepEqual(got, map[string]string{"cover.jpg": previewToken("v1")}) {
			t.Fatalf("ready %v, error %v", got, err)
		}
	}
	var count, priority int
	if err := f.db.QueryRow("SELECT count(*), sum(priority) FROM library_thumbnails").Scan(&count, &priority); err != nil || count != 3 || priority != 0 {
		t.Fatalf("rows %d, priority %d, error %v", count, priority, err)
	}
}

func TestLegacyVideoPosterRefresh(t *testing.T) {
	ctx := t.Context()
	f := setup(t, func(_ context.Context, file *os.File) ([]byte, error) { return io.ReadAll(file) })
	info := f.write("film.mkv", "replacement")
	f.write("cover.png", "photo")
	f.scan()
	if _, err := f.db.Exec("UPDATE library_thumbnails SET state='ready',jpeg=X'6f6c64'"); err != nil {
		t.Fatal(err)
	}
	f.Notify(1)
	f.scan()
	check := func(want string) {
		t.Helper()
		data, state, err := f.Thumbnail(ctx, 1, "film.mkv", info)
		if err != nil || state != "ready" || string(data) != want {
			t.Fatal(string(data), state, err)
		}
	}
	token := func() string {
		t.Helper()
		m, err := f.ReadyPreviews(ctx, 1, []string{"film.mkv", "cover.png"})
		if err != nil || len(m) != 2 || !MatchesFileVersion(info, m["film.mkv"]) {
			t.Fatal(m, err)
		}
		return m["film.mkv"]
	}
	old := token()
	check("old")
	f.write("new.mp4", "new")
	f.Notify(1)
	f.scan()
	next := func(want string) job {
		t.Helper()
		j, err := f.next(ctx)
		if err != nil || j.name != want {
			t.Fatal(j, err)
		}
		return j
	}
	if err := f.process(ctx, next("new.mp4")); err != nil {
		t.Fatal(err)
	}
	j := next("film.mkv")
	check("old")
	if err := f.fail(ctx, j, ErrUnsupportedThumbnail); err != nil {
		t.Fatal(err)
	}
	check("old")
	if token() != old {
		t.Fatal("failed refresh changed visible revision")
	}
	if err := f.Retry(ctx, 1); err != nil {
		t.Fatal(err)
	}
	j = next("film.mkv")
	if _, err := New(f.db, f.render); err != nil {
		t.Fatal(err)
	}
	check("old")
	if err := f.process(ctx, next("film.mkv")); err != nil {
		t.Fatal(err)
	}
	check("replacement")
	if token() == old {
		t.Fatal("missing new cache token")
	}
	f.Notify(1)
	f.scan()
	if _, err := f.next(ctx); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("unexpected repeated refresh", err)
	}
	info = f.write("film.mkv", "different file contents")
	f.Notify(1)
	f.scan()
	if data, state, err := f.Thumbnail(ctx, 1, "film.mkv", info); len(data) != 0 || state != "queued" || err != nil {
		t.Fatal("stale data for changed source", state, err)
	}
}

func TestAbsentCoverIsCompletedUntilSourceChanges(t *testing.T) {
	f := setup(t, func(context.Context, *os.File) ([]byte, error) { return nil, ErrNoCover })
	const name = "music.FLAC"
	ctx := t.Context()
	info := f.write(name, "no attached picture")
	f.scan()
	j, err := f.next(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err = f.process(ctx, j); err != nil {
		t.Fatal(err)
	}
	data, state, err := f.Thumbnail(ctx, 1, name, info)
	if err != nil || len(data) != 0 || state != "unsupported" {
		t.Fatal(state, err)
	}
	if ready, err := f.ReadyPreviews(ctx, 1, []string{name}); err != nil || len(ready) != 0 {
		t.Fatal(ready, err)
	}
	if status := f.status(); status.Completed != 1 || status.Failed != 0 {
		t.Fatal(status)
	}
	f.Notify(1)
	f.scan()
	if _, err = f.next(ctx); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	f.write(name, "changed audio file")
	f.Notify(1)
	f.scan()
	if j, err = f.next(ctx); err != nil || j.name != name {
		t.Fatal(j, err)
	}
}
