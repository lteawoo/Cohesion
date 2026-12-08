package libraryindex

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestContinueFilesFiltersBeforeLimit(t *testing.T) {
	f := setup(t, nil)
	ctx := t.Context()
	if _, err := f.db.Exec("INSERT INTO users(username,password_hash,nickname) VALUES('a','hash','a'),('b','hash','b')"); err != nil {
		t.Fatal(err)
	}
	names := []string{"fourth.pdf", "older.pdf", "reading.cbz", "watch.mp4", "read.pdf", "ended.mp4", "removed.pdf", "replaced.pdf", "private.pdf"}
	for _, name := range names {
		f.write(name, "original")
	}
	f.Notify(1)
	f.scan()
	for _, name := range names {
		source, err := InspectProgressSource(f.dir, name)
		if err != nil {
			t.Fatal(err)
		}
		userID := int64(1)
		if name == "private.pdf" {
			userID = 2
		}
		p := FileProgress{ProgressFile: ProgressFile{SpaceID: 1, Path: name}, Kind: "page", Position: 2, Total: 5}
		if IsVideo(name) {
			p.Kind = "video"
		}
		if name == "read.pdf" || name == "ended.mp4" {
			p.Position = p.Total
		}
		if err := f.SaveProgress(ctx, userID, p, source); err != nil {
			t.Fatal(err)
		}
		if err := f.RecordOpened(ctx, userID, 1, name); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Remove(filepath.Join(f.dir, "removed.pdf")); err != nil {
		t.Fatal(err)
	}
	f.write("replaced.pdf", "another edition")
	list := func(user int64, spaces []int64, want ...string) {
		t.Helper()
		files, err := f.ContinueFiles(ctx, user, spaces)
		if err != nil {
			t.Fatal(err)
		}
		var paths []string
		for _, file := range files {
			paths = append(paths, file.Path)
			if file.Position != 2 || file.Total != 5 {
				t.Fatalf("unexpected position %+v", file)
			}
		}
		if !slices.Equal(paths, want) {
			t.Fatalf("got %v, want %v", paths, want)
		}
	}
	list(1, []int64{1}, "watch.mp4", "reading.cbz", "older.pdf")
	list(2, []int64{1}, "private.pdf")
	list(1, []int64{2})
	if err := f.RecordOpened(ctx, 1, 1, "older.pdf"); err != nil {
		t.Fatal(err)
	}
	list(1, []int64{1}, "older.pdf", "watch.mp4", "reading.cbz")
}
