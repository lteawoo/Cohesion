package libraryindex

import (
	"testing"
	"time"
)

func TestThumbnailToolChangesRecoverOldFailures(t *testing.T) {
	f := setup(t, nil)
	const cached = "cache"
	seed := func(name, reason string) {
		t.Helper()
		// Diagnostic rows outlive the activity panel's recent history.
		_, err := f.db.Exec(`INSERT INTO library_thumbnails(space_id,path,folder,version,state,failure_reason,attempts,updated)
   VALUES(1,?,'','v','failed',?,3,?)`, name, reason, time.Now().Add(-48*time.Hour).UnixMilli())
		if err != nil {
			t.Fatal(err)
		}
	}
	state := func(name, want string) {
		t.Helper()
		var got string
		if err := f.db.QueryRow("SELECT state FROM library_thumbnails WHERE path=?", name).Scan(&got); err != nil || got != want {
			t.Fatal(name, got, err)
		}
	}
	refresh := func(sig string) {
		t.Helper()
		// Recreate the service, retaining the same process-independent SQLite state.
		s, err := New(f.db, nil)
		if err != nil {
			t.Fatal(err)
		}
		if err = s.RefreshThumbnailTools(t.Context(), sig); err != nil {
			t.Fatal(err)
		}
	}
	seed("legacy.jpg", "unknown")
	seed("missing.mp4", "toolMissing")
	seed("incompatible.mkv", "toolIncompatible")
	seed("bad.png", "decodeFailed")
	if _, err := f.db.Exec("INSERT INTO library_thumbnails(space_id,path,folder,version,state,jpeg) VALUES(1,'ok.mp4','','v','ready',?)", []byte(cached)); err != nil {
		t.Fatal(err)
	}
	refresh("")
	state("legacy.jpg", "queued")
	state("missing.mp4", "failed")
	state("incompatible.mkv", "failed")
	seed("late.jpg", "unknown")
	refresh("")
	state("late.jpg", "failed")
	refresh("v1")
	state("missing.mp4", "queued")
	state("incompatible.mkv", "queued")
	state("late.jpg", "failed")
	state("bad.png", "failed")
	seed("requires-newer.mp4", "toolIncompatible")
	refresh("v1")
	state("requires-newer.mp4", "failed")
	refresh("v2")
	state("requires-newer.mp4", "queued")
	seed("missing-later.mp4", "toolMissing")
	refresh("")
	state("missing-later.mp4", "failed")
	refresh("v2")
	state("missing-later.mp4", "queued")
	var jpeg []byte
	var attempts, due int
	if err := f.db.QueryRow("SELECT jpeg FROM library_thumbnails WHERE path='ok.mp4' AND state='ready'").Scan(&jpeg); err != nil || string(jpeg) != cached {
		t.Fatal(jpeg, err)
	}
	if err := f.db.QueryRow("SELECT attempts,next_attempt FROM library_thumbnails WHERE path='missing.mp4'").Scan(&attempts, &due); err != nil || attempts != 0 || due != 0 {
		t.Fatal(attempts, due, err)
	}
}
func TestInitialAvailableToolAndRollback(t *testing.T) {
	f := setup(t, nil)
	if _, err := f.db.Exec(`INSERT INTO library_thumbnails(space_id,path,folder,version,state) VALUES(1,'clip.mp4','','v','queued');
 UPDATE library_thumbnails SET state='running' WHERE path='clip.mp4';
 UPDATE library_thumbnails SET state='failed',failure_reason='toolMissing' WHERE path='clip.mp4';
 CREATE TRIGGER reject_retry BEFORE UPDATE ON library_thumbnails BEGIN SELECT RAISE(ABORT,'test failure'); END;`); err != nil {
		t.Fatal(err)
	}
	before := f.report(1).Recent[0]
	if err := f.RefreshThumbnailTools(t.Context(), "present"); err == nil {
		t.Fatal("expected recovery failure")
	}
	var count int
	if err := f.db.QueryRow("SELECT COUNT(*) FROM library_thumbnail_tools").Scan(&count); err != nil || count != 0 {
		t.Fatal(count, err)
	}
	if _, err := f.db.Exec("DROP TRIGGER reject_retry"); err != nil {
		t.Fatal(err)
	}
	if err := f.RefreshThumbnailTools(t.Context(), "present"); err != nil {
		t.Fatal(err)
	}
	after := f.report(1)
	if len(after.Active) != 1 || len(after.Recent) != 1 || after.Recent[0].ID != before.ID || after.Recent[0].FailureReasons["clip.mp4"] != FailureToolMissing {
		t.Fatal(after)
	}
	var current string
	if err := f.db.QueryRow("SELECT state FROM library_thumbnails WHERE path='clip.mp4'").Scan(&current); err != nil || current != "queued" {
		t.Fatal(current, err)
	}
}
