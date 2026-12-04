package libraryindex

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"taeu.kr/cohesion/internal/platform/database"
)

func TestRecentFilesAcrossUpgradeAndScans(t *testing.T) {
	f := setup(t, nil)
	ctx := t.Context()
	if _, err := f.db.Exec("INSERT INTO users(username,password_hash,nickname) VALUES('first','hash','a'),('second','hash','b')"); err != nil {
		t.Fatal(err)
	}
	f.write("old.txt", "pre-existing")
	f.Notify(1)
	f.scan()
	// An upgraded catalog already has indexed paths and no recent-files baseline.
	if _, err := f.db.Exec("DROP TRIGGER library_recent_space_delete; DROP TRIGGER library_recent_user_delete; DROP TABLE library_recent_baselines; DROP TABLE library_recent_added; DROP TABLE library_recent_opened"); err != nil {
		t.Fatal(err)
	}
	if err := database.Migrate(ctx, f.db); err != nil {
		t.Fatal(err)
	}
	f.write("other.txt", "unindexed at upgrade")
	f.NotifyPath(1, "old.txt")
	f.scan()
	list := func(kind string, user int64, spaces []int64) []RecentFile {
		t.Helper()
		rows, err := f.Recent(ctx, kind, user, spaces, 10)
		if err != nil {
			t.Fatal(err)
		}
		return rows
	}
	ids := []int64{1}
	if got := list("added", 1, ids); len(got) != 0 {
		t.Fatalf("initial additions %v", got)
	}
	f.write("folder/new.txt", "a")
	p := filepath.Join(f.dir, "folder", "new.txt")
	oldTime := time.Date(2005, 1, 12, 0, 0, 0, 0, time.UTC)
	if err := os.Chtimes(p, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}
	f.Notify(1)
	f.scan()
	first := list("added", 2, ids)
	if len(first) != 1 || first[0].Path != "folder/new.txt" || first[0].ParentPath != "folder" || !first[0].ModTime.Equal(oldTime) || first[0].EventTime.Before(time.Now().Add(-time.Minute)) {
		t.Fatalf("additions %v", first)
	}
	f.write("folder/new.txt", "bc")
	f.NotifyPath(1, "folder/new.txt")
	f.scan()
	f.Notify(1)
	f.scan()
	repeated := list("added", 1, ids)
	if len(repeated) != 1 || repeated[0].Size != 2 || !repeated[0].EventTime.Equal(first[0].EventTime) {
		t.Fatalf("updated %v", repeated)
	}
	record := func(id int64, p string) {
		t.Helper()
		if err := f.RecordOpened(ctx, id, 1, p); err != nil {
			t.Fatal(err)
		}
	}
	record(2, "old.txt")
	record(1, "old.txt")
	record(1, "folder/new.txt")
	record(1, "old.txt")
	opened := list("opened", 1, ids)
	if len(opened) != 2 || opened[0].Path != "old.txt" || opened[1].Path != "folder/new.txt" {
		t.Fatalf("opened %v", opened)
	}
	if others := list("opened", 2, ids); len(others) != 1 || others[0].Path != "old.txt" {
		t.Fatalf("other account %v", others)
	}
	if hidden := list("opened", 1, []int64{2}); len(hidden) != 0 {
		t.Fatalf("revoked space %v", hidden)
	}
	if _, err := f.db.Exec("UPDATE library_space_state SET offline=1 WHERE space_id=1"); err != nil {
		t.Fatal(err)
	}
	if len(list("added", 1, ids))+len(list("opened", 1, ids)) != 0 {
		t.Fatal("offline content visible")
	}
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	f.Notify(1)
	f.scan()
	f.write("folder/new.txt", "replacement")
	f.Notify(1)
	f.scan()
	replaced := list("added", 1, ids)
	if len(replaced) != 1 || !replaced[0].EventTime.After(first[0].EventTime) {
		t.Fatalf("re-added %v", replaced)
	}
	if len(list("opened", 1, ids)) != 1 {
		t.Fatal("deleted title returned to open history")
	}
	if err := database.Migrate(ctx, f.db); err != nil {
		t.Fatal(err)
	}
	if after := list("added", 1, ids); len(after) != 1 || after[0].EventTime != replaced[0].EventTime {
		t.Fatalf("reran migrations: %v", after)
	}
	if _, err := f.db.Exec("DELETE FROM users WHERE id=1"); err != nil {
		t.Fatal(err)
	}
	if len(list("opened", 1, ids)) != 0 || len(list("opened", 2, ids)) != 1 {
		t.Fatal("account deletion did not isolate history")
	}
	if _, err := f.db.Exec("DELETE FROM space WHERE id=1"); err != nil {
		t.Fatal(err)
	}
	var retained int
	if err := f.db.QueryRow(`SELECT (SELECT COUNT(*) FROM library_recent_baselines)
 + (SELECT COUNT(*) FROM library_recent_added) + (SELECT COUNT(*) FROM library_recent_opened)`).Scan(&retained); err != nil || retained != 0 {
		t.Fatalf("space cleanup retained %d: %v", retained, err)
	}
}
