package database

import (
	"database/sql"
	"testing"
)

func TestActivityAdoptsOnlyOutstandingLegacyJobs(t *testing.T) {
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err = db.Exec("CREATE TABLE space (id INTEGER PRIMARY KEY);INSERT INTO space VALUES(1);" + libraryJobsDDL); err != nil {
		t.Fatal(err)
	}
	for _, state := range []string{"ready", "failed", "queued", "running"} {
		if _, err = db.Exec("INSERT INTO library_thumbnails(space_id,path,folder,version,state) VALUES(1,?,?,'v',?)", state, state, state); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 2; i++ {
		if err = installLibraryActivity(t.Context(), db); err != nil {
			t.Fatal(err)
		}
	}
	var rows, total int
	if err = db.QueryRow("SELECT COUNT(*),SUM(total) FROM library_activity WHERE finished IS NULL").Scan(&rows, &total); err != nil || rows != 2 || total != 2 {
		t.Fatal(rows, total, err)
	}
	if err = db.QueryRow("SELECT COUNT(*) FROM library_activity WHERE finished IS NOT NULL").Scan(&rows); err != nil || rows != 0 {
		t.Fatal(rows, err)
	}
}

func TestMigrateThumbnailFailureReasonsPreservesPriorHistory(t *testing.T) {
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if err = Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	// Reconstruct the previous release's layout, including an existing failed job and recent result.
	_, err = db.Exec(`DROP TRIGGER library_activity_rendered;
 DROP INDEX library_processing_counts_v2;
 DROP INDEX library_processing_failures;
 ALTER TABLE library_thumbnails DROP COLUMN poster_revision;
 ALTER TABLE library_thumbnails DROP COLUMN retry_reason;
 ALTER TABLE library_thumbnails DROP COLUMN failure_reason;
 ALTER TABLE library_activity_failures DROP COLUMN reason;
 INSERT INTO space(space_name,space_path) VALUES('s','/s');
 INSERT INTO library_thumbnails(space_id,path,folder,version,state,attempts) VALUES(1,'x.mkv','','v','failed',3);
 INSERT INTO library_activity(id,space_id,kind,started,finished,total,failed) VALUES(1,1,'thumbnail',1,unixepoch()*1000,1,1);
 INSERT INTO library_activity_failures(activity_id,path) VALUES(1,'x.mkv');`)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err = Migrate(t.Context(), db); err != nil {
			t.Fatal(err)
		}
	}
	var code, history, state string
	var attempts int
	err = db.QueryRow("SELECT t.failure_reason,t.state,t.attempts,f.reason FROM library_thumbnails t JOIN library_activity_failures f ON f.path=t.path").Scan(&code, &state, &attempts, &history)
	if err != nil || code != "unknown" || history != "unknown" || state != "failed" || attempts != 3 {
		t.Fatal(code, state, attempts, history, err)
	}
}
