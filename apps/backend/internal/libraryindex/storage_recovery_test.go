package libraryindex

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestStorageRecoveryWithProgress(t *testing.T) {
	ctx := t.Context()
	f := setup(t, func(_ context.Context, file *os.File) ([]byte, error) { return io.ReadAll(file) })
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	_, err := f.db.Exec("INSERT INTO users(username,password_hash,nickname) VALUES('a','hash','a')")
	must(err)
	const name = "same.mkv"
	info := f.write(name, "old")
	key := ProgressFile{SpaceID: 1, Path: name, Size: info.Size(), ModTime: info.ModTime().UTC().Format(time.RFC3339Nano)}
	source := func() ProgressSource {
		t.Helper()
		current, err := InspectProgressSource(f.dir, name)
		must(err)
		return current
	}
	save := func(p float64) {
		must(f.SaveProgress(ctx, 1, FileProgress{ProgressFile: key, Kind: "video", Position: p, Total: 120}, source()))
	}
	check := func(want string, p float64) {
		t.Helper()
		s := source()
		if !key.Matches(s.FileInfo) {
			t.Fatal("metadata differs")
		}
		data, state, e := f.Thumbnail(ctx, 1, name, s.FileInfo)
		must(e)
		if string(data) != want || state != "ready" {
			t.Fatalf("thumbnail=%s %q", state, data)
		}
		found, e := f.Search(ctx, []int64{1}, "same", 5)
		must(e)
		if len(found) != 1 || found[0].Path != name {
			t.Fatalf("search=%v", found)
		}
		rec, e := f.ProgressFor(ctx, 1, []ProgressFile{key})
		must(e)
		var pos float64
		for _, r := range rec {
			if r.MatchesSource(f.dir, s) {
				pos = r.Position
			}
		}
		if pos != p {
			t.Fatalf("progress=%v want %v", pos, p)
		}
		t.Logf("thumbnail=%s search=1 visiblePosition=%.1f", data, pos)
	}
	process := func() {
		t.Helper()
		job, err := f.next(ctx)
		must(err)
		must(f.process(ctx, job))
	}
	f.scan()
	process()
	save(33.5)
	check("old", 33.5)
	held := filepath.Join(t.TempDir(), "parked")
	must(os.Rename(f.dir, held))
	f.Notify(1)
	f.scan()
	if !f.status().Offline || f.status().Discovered != 1 {
		t.Fatal("offline lost index")
	}
	must(os.Rename(held, f.dir))
	f.Notify(1)
	f.scan()
	check("old", 33.5)
	must(os.Rename(f.dir, held))
	f.write(name, "new")
	must(os.Chtimes(filepath.Join(f.dir, name), info.ModTime(), info.ModTime()))
	f.Notify(1)
	f.scan()
	if !f.status().Offline {
		t.Fatal("unconfirmed replacement online")
	}
	tok, err := f.ConnectionToken(ctx, 1, f.dir)
	must(err)
	must(f.Reconnect(ctx, 1, f.dir, tok))
	f.scan()
	if f.status().Pending != 1 {
		t.Fatal("no fresh thumbnail job after swap")
	}
	process()
	check("new", 0)
	save(49.5)
	f.Service, err = New(f.db, func(_ context.Context, file *os.File) ([]byte, error) { return io.ReadAll(file) })
	must(err)
	f.scan()
	check("new", 49.5)
}
