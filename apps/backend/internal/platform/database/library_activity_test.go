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
