package libraryindex

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// kqueue implicitly opens files beside a watched space. WatchList omits them.
func openCopies(t *testing.T, path string) int {
	t.Helper()
	var file unix.Stat_t
	if err := unix.Stat(path, &file); err != nil {
		t.Fatal(err)
	}
	// ReadDir may lstat a descriptor that closed during enumeration.
	dir, err := os.Open("/dev/fd")
	if err != nil {
		t.Fatal(err)
	}
	defer dir.Close()
	entries, err := dir.Readdirnames(-1)
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, entry := range entries {
		fd, err := strconv.Atoi(entry)
		if err != nil {
			continue
		}
		var st unix.Stat_t
		if unix.Fstat(fd, &st) == nil && st.Dev == file.Dev && st.Ino == file.Ino {
			count++
		}
	}
	return count
}

func TestCatalogRetiresImplicitWatches(t *testing.T) {
	f := setup(t, nil)
	if err := f.replaceWatcher(t.Context()); err != nil {
		t.Fatal(err)
	}
	defer func() { f.watcher.stop() }()
	f.scan()
	for range 3 {
		parent := t.TempDir()
		root := filepath.Join(parent, "share")
		sibling := filepath.Join(parent, "hostkey")
		if err := os.Mkdir(root, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(sibling, nil, 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := f.db.Exec("INSERT INTO space(space_name,space_path) VALUES('temporary',?)", root); err != nil {
			t.Fatal(err)
		}
		f.Notify(0)
		f.scan()
		old := f.watcher
		if openCopies(t, sibling) != 1 || slices.Contains(old.WatchList(), sibling) {
			t.Fatal("expected one implicit sibling watch")
		}
		if _, err := f.db.Exec("DELETE FROM space WHERE space_path=?", root); err != nil {
			t.Fatal(err)
		}
		f.Notify(0)
		f.scan()
		if old == f.watcher || openCopies(t, sibling) != 0 {
			t.Fatal("retired watcher or sibling descriptor survived the full scan")
		}
		if !slices.Contains(f.watcher.WatchList(), f.dir) {
			t.Fatal("remaining root was not watched")
		}
	}
	f.write("live.txt", "after replacement")
	deadline := time.After(5 * time.Second)
	for {
		select {
		case <-deadline:
			t.Fatal("no update from remaining root")
		case <-f.changed:
			f.scan()
			var count int
			if err := f.db.QueryRow("SELECT count(*) FROM file_search_index WHERE name='live.txt'").Scan(&count); err != nil {
				t.Fatal(err)
			}
			if count == 1 {
				return
			}
		}
	}
}
