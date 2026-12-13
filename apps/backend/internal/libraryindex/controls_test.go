package libraryindex

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func (f fixture) detail() IndexDetail {
	f.t.Helper()
	d, err := f.IndexDetail(f.t.Context(), 1)
	if err != nil {
		f.t.Fatal(err)
	}
	return d
}
func (f fixture) configure(p Policy) {
	f.t.Helper()
	if e := f.SavePolicy(f.t.Context(), 1, p); e != nil {
		f.t.Fatal(e)
	}
	f.scan()
}
func TestExcludeFolderAndExtensionPreservesPersonalState(t *testing.T) {
	f := setup(t, nil)
	ctx := t.Context()
	if _, err := f.db.Exec("INSERT INTO users(username,password_hash,nickname) VALUES ('one','h','one')"); err != nil {
		t.Fatal(err)
	}
	f.scan()
	const name = "movies/film.mp4"
	f.write(name, "original")
	f.write("movies2/film.mp4", "keep")
	f.write("movies2/test.TmP", "temp")
	f.Notify(1)
	f.scan()
	if err := f.PinFavorite(ctx, 1, 1, name, false); err != nil {
		t.Fatal(err)
	}
	src, err := InspectProgressSource(f.dir, name)
	if err != nil {
		t.Fatal(err)
	}
	if err = f.RecordOpened(ctx, 1, 1, name); err != nil {
		t.Fatal(err)
	}
	if err = f.SaveProgress(ctx, 1, FileProgress{ProgressFile: ProgressFile{SpaceID: 1, Path: name}, Kind: "video", Position: 12, Total: 100}, src); err != nil {
		t.Fatal(err)
	}
	p := f.detail().Policy
	p.Folders = []string{"movies"}
	p.Extensions = []string{".TMP"}
	f.configure(p)
	if !errors.Is(f.SavePolicy(ctx, 1, p), ErrStalePolicy) {
		t.Fatal("stale settings overwritten")
	}
	f.NotifyPath(1, name)
	f.scan()
	d := f.detail()
	if d.Files != 1 || d.Folders != 1 || d.Checked == 0 || d.History[0].Excluded != 3 || d.History[0].Removed != 0 {
		t.Fatalf("%+v", d)
	}
	ids := []int64{1}
	found, err := f.Search(ctx, ids, "film", 10)
	if err != nil || len(found) != 1 || found[0].Path != "movies2/film.mp4" {
		t.Fatal(found, err)
	}
	recent, err := f.Recent(ctx, "added", 1, ids, 10)
	if err != nil || len(recent) != 1 {
		t.Fatal(recent, err)
	}
	files, err := f.ContinueFiles(ctx, 1, ids)
	if err != nil || len(files) != 1 || files[0].Position != 12 || files[0].Path != name {
		t.Fatal(files, err)
	}
	pins, err := f.Favorites(ctx, 1, ids)
	if err != nil || len(pins) != 1 {
		t.Fatal(pins, err)
	}
	if _, state, err := f.Thumbnail(ctx, 1, name, src); err != nil || state != "unsupported" {
		t.Fatal(state, err)
	}
	if data, err := os.ReadFile(filepath.Join(f.dir, name)); err != nil || string(data) != "original" {
		t.Fatal(err)
	}
	p = d.Policy
	p.Folders = []string{}
	p.Extensions = []string{}
	f.configure(p)
	if f.detail().Files != 3 {
		t.Fatal("did not restore search")
	}
}
func TestPauseStopsBothQueuesAndResumesWithFullScan(t *testing.T) {
	f := setup(t, nil)
	ctx := t.Context()
	f.write("before.jpg", "x")
	f.scan()
	p := f.detail().Policy
	p.Paused = true
	f.configure(p)
	f.write("during.jpg", "x")
	f.Notify(0)
	f.scan()
	if f.detail().Files != 1 {
		t.Fatal("indexed while paused")
	}
	if _, err := f.next(ctx); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	restarted, err := New(f.db, nil)
	if err != nil {
		t.Fatal(err)
	}
	f.Service = restarted
	f.scan()
	if f.detail().Files != 1 {
		t.Fatal("pause lost")
	}
	p = f.detail().Policy
	p.Paused = false
	f.configure(p)
	if f.detail().Files != 2 {
		t.Fatal("missed changes")
	}
	if _, err = f.nextSlot(ctx, 1); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	if err = f.SetWorkers(ctx, 5); !errors.Is(err, ErrInvalidPolicy) {
		t.Fatal(err)
	}
	if err = f.SetWorkers(ctx, 2); err != nil {
		t.Fatal(err)
	}
	if _, err = f.nextSlot(ctx, 1); err != nil {
		t.Fatal(err)
	}
}
func TestPolicyValidationAndHistoryBounds(t *testing.T) {
	f := setup(t, nil)
	ctx := t.Context()
	for _, dir := range []string{"../other", "/root", ".", "movies/../test", "a//b", "a/.hidden", "C:\\drive", ""} {
		p := f.detail().Policy
		p.Folders = []string{dir}
		if !errors.Is(f.SavePolicy(ctx, 1, p), ErrInvalidPolicy) {
			t.Fatal(dir)
		}
	}
	for i := 0; i < 105; i++ {
		f.write(fmt.Sprintf("file-%d.txt", i), "a")
	}
	f.scan()
	d := f.detail()
	if d.History[0].Added != 105 || len(d.History[0].Changes) != 100 {
		t.Fatal("history not bounded")
	}
	if _, err := f.db.Exec("UPDATE library_scan_history SET finished=?", time.Now().AddDate(0, 0, -29).UnixMilli()); err != nil {
		t.Fatal(err)
	}
	if len(f.detail().History) != 1 {
		t.Fatal("early expiry")
	}
	if _, err := f.db.Exec("UPDATE library_scan_history SET finished=?", time.Now().AddDate(0, 0, -31).UnixMilli()); err != nil {
		t.Fatal(err)
	}
	if len(f.detail().History) != 0 {
		t.Fatal("expired history visible")
	}
	f.Notify(0)
	f.scan()
	var n int
	if err := f.db.QueryRow("SELECT COUNT(*) FROM library_scan_history").Scan(&n); err != nil || n != 0 {
		t.Fatal(n, err)
	}
}
func TestPriorityAndWorkerLimit(t *testing.T) {
	ctx := t.Context()
	start := make(chan string, 4)
	stop := make(chan struct{})
	f := setup(t, func(ctx context.Context, file *os.File) ([]byte, error) {
		start <- filepath.Base(file.Name())
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-stop:
			return []byte("ok"), nil
		}
	})
	f.write("one.jpg", "x")
	f.write("two.jpg", "x")
	f.scan()
	dir := t.TempDir()
	id := insertSearchSpace(t, f.db, "priority", dir)
	if err := os.WriteFile(filepath.Join(dir, "high.jpg"), []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	p := f.detail().Policy
	p.Priority = 1
	if err := f.SavePolicy(ctx, id, p); err != nil {
		t.Fatal(err)
	}
	f.Notify(id)
	f.scan()
	run, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { defer close(done); f.Run(run) }()
	defer func() { cancel(); close(stop); <-done }()
	select {
	case name := <-start:
		if name != "high.jpg" {
			t.Fatal(name)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no work")
	}
	select {
	case <-start:
		t.Fatal("exceeded one slot")
	case <-time.After(100 * time.Millisecond):
	}
	if err := f.SetWorkers(ctx, 2); err != nil {
		t.Fatal(err)
	}
	select {
	case <-start:
	case <-time.After(3 * time.Second):
		t.Fatal("no second slot")
	}
	select {
	case <-start:
		t.Fatal("exceeded two slots")
	case <-time.After(100 * time.Millisecond):
	}
}
