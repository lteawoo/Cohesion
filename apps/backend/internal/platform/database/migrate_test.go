package database

import (
	"context"
	"database/sql"
	"testing"

	_ "github.com/ncruces/go-sqlite3/driver"
	_ "github.com/ncruces/go-sqlite3/embed"
)

func TestMigrate_RemovesSpaceDescriptionColumnAndPreservesData(t *testing.T) {
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer db.Close()

	ctx := context.Background()
	statements := []string{
		`CREATE TABLE users (
			id            INTEGER PRIMARY KEY AUTOINCREMENT,
			username      TEXT NOT NULL UNIQUE,
			password_hash TEXT NOT NULL,
			nickname      TEXT NOT NULL,
			role          TEXT NOT NULL DEFAULT 'user',
			created_at    TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
			updated_at    TIMESTAMP DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE space (
			id              INTEGER PRIMARY KEY AUTOINCREMENT,
			space_name      TEXT NOT NULL,
			space_desc      TEXT,
			space_path      TEXT NOT NULL,
			icon            TEXT,
			space_category  TEXT,
			quota_bytes     INTEGER,
			created_at      TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
			created_user_id TEXT,
			updated_at      TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
			updated_user_id TEXT
		)`,
		`CREATE TABLE trash_items (
			id            INTEGER PRIMARY KEY AUTOINCREMENT,
			space_id      INTEGER NOT NULL,
			original_path TEXT NOT NULL,
			storage_path  TEXT NOT NULL,
			item_name     TEXT NOT NULL,
			is_dir        INTEGER NOT NULL DEFAULT 0,
			item_size     INTEGER NOT NULL DEFAULT 0,
			deleted_by    TEXT NOT NULL,
			deleted_at    TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
			UNIQUE (space_id, storage_path),
			FOREIGN KEY (space_id) REFERENCES space(id) ON DELETE CASCADE
		)`,
		`CREATE TABLE audit_logs (
			id            INTEGER PRIMARY KEY AUTOINCREMENT,
			occurred_at   TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
			actor         TEXT NOT NULL,
			action        TEXT NOT NULL,
			result        TEXT NOT NULL,
			target        TEXT NOT NULL,
			request_id    TEXT NOT NULL,
			space_id      INTEGER,
			metadata_json TEXT NOT NULL DEFAULT '{}',
			FOREIGN KEY (space_id) REFERENCES space(id) ON DELETE SET NULL
		)`,
		`CREATE TABLE user_space_permissions (
			user_id     INTEGER NOT NULL,
			space_id    INTEGER NOT NULL,
			permission  TEXT NOT NULL,
			created_at  TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
			updated_at  TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
			PRIMARY KEY (user_id, space_id),
			CHECK (permission IN ('read', 'write', 'manage')),
			FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE,
			FOREIGN KEY (space_id) REFERENCES space(id) ON DELETE CASCADE
		)`,
		`INSERT INTO users(id, username, password_hash, nickname, role) VALUES (1, 'admin', 'hash', 'Admin', 'admin')`,
		`INSERT INTO space(id, space_name, space_desc, space_path, quota_bytes) VALUES (1, 'alpha', 'unused', '/tmp/alpha', 1048576)`,
		`INSERT INTO trash_items(id, space_id, original_path, storage_path, item_name, deleted_by) VALUES (1, 1, '/tmp/alpha/report.txt', '.trash/report.txt', 'report.txt', 'admin')`,
		`INSERT INTO audit_logs(id, actor, action, result, target, request_id, space_id, metadata_json) VALUES (1, 'admin', 'space.update', 'success', 'alpha', 'req-1', 1, '{}')`,
		`INSERT INTO user_space_permissions(user_id, space_id, permission) VALUES (1, 1, 'manage')`,
	}

	for _, stmt := range statements {
		if _, err := db.ExecContext(ctx, stmt); err != nil {
			t.Fatalf("setup statement failed: %v", err)
		}
	}

	// Simulate the search tables from installations predating the space rebuild.
	if _, err := db.ExecContext(ctx, searchIndexDDL); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(ctx, db); err != nil {
		t.Fatalf("migrate db: %v", err)
	}

	hasDescriptionColumn, err := tableHasColumn(ctx, db, "space", "space_desc")
	if err != nil {
		t.Fatalf("check space_desc column: %v", err)
	}
	if hasDescriptionColumn {
		t.Fatal("expected space_desc column to be removed")
	}

	var (
		spaceName   string
		spacePath   string
		quotaBytes  int64
		trashCount  int
		auditCount  int
		accessCount int
	)

	if err := db.QueryRowContext(ctx, "SELECT space_name, space_path, quota_bytes FROM space WHERE id = 1").Scan(&spaceName, &spacePath, &quotaBytes); err != nil {
		t.Fatalf("query migrated space: %v", err)
	}
	if spaceName != "alpha" || spacePath != "/tmp/alpha" || quotaBytes != 1048576 {
		t.Fatalf("unexpected migrated space row: %q %q %d", spaceName, spacePath, quotaBytes)
	}

	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM trash_items WHERE space_id = 1").Scan(&trashCount); err != nil {
		t.Fatalf("query trash_items: %v", err)
	}
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM audit_logs WHERE space_id = 1").Scan(&auditCount); err != nil {
		t.Fatalf("query audit_logs: %v", err)
	}
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM user_space_permissions WHERE space_id = 1").Scan(&accessCount); err != nil {
		t.Fatalf("query user_space_permissions: %v", err)
	}

	var parent string
	if err := db.QueryRowContext(ctx, `SELECT "table" FROM pragma_foreign_key_list('file_requests') WHERE "from"='space_id'`).Scan(&parent); err != nil || parent != "space" {
		t.Fatalf("file request space foreign key after migration: %s, %v", parent, err)
	}

	for _, name := range []string{"file_search_index", "file_search_index_state"} {
		if err := db.QueryRowContext(ctx, `SELECT "table" FROM pragma_foreign_key_list(?) WHERE "from"='space_id'`, name).Scan(&parent); err != nil || parent != "space" {
			t.Fatalf("%s parent after legacy migration: %q, %v", name, parent, err)
		}
	}
	if _, err := db.ExecContext(ctx, "PRAGMA foreign_keys=ON; INSERT INTO file_search_index_state(space_id) VALUES(1)"); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	var stateCount int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM file_search_index_state").Scan(&stateCount); err != nil || stateCount != 1 {
		t.Fatalf("valid index must survive subsequent startup: %d, %v", stateCount, err)
	}
	if trashCount != 1 || auditCount != 1 || accessCount != 1 {
		t.Fatalf("expected migrated related rows to be preserved, got trash=%d audit=%d permissions=%d", trashCount, auditCount, accessCount)
	}
}

func TestMigrateUserTokenVersion(t *testing.T) {
	for _, legacy := range []bool{false, true} {
		name := "fresh"
		if legacy {
			name = "legacy"
		}
		t.Run(name, func(t *testing.T) {
			db, err := sql.Open("sqlite3", ":memory:")
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			ctx := t.Context()
			const insert = "INSERT INTO users (username, password_hash, nickname) VALUES ('member', 'original-hash', 'Member')"
			if legacy {
				_, err := db.ExecContext(ctx, `CREATE TABLE users (
					id INTEGER PRIMARY KEY, username TEXT NOT NULL UNIQUE, password_hash TEXT NOT NULL,
					nickname TEXT NOT NULL, role TEXT NOT NULL DEFAULT 'user',
					created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP, updated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
				)`)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := db.ExecContext(ctx, insert); err != nil {
					t.Fatal(err)
				}
			}
			if err := Migrate(ctx, db); err != nil {
				t.Fatal(err)
			}
			if !legacy {
				if _, err := db.ExecContext(ctx, insert); err != nil {
					t.Fatal(err)
				}
			}
			check := func(want int64) {
				t.Helper()
				var version int64
				var hash string
				err := db.QueryRowContext(ctx, "SELECT token_version, password_hash FROM users WHERE username = 'member'").Scan(&version, &hash)
				if err != nil || version != want || hash != "original-hash" {
					t.Fatalf("version=%d hash=%q err=%v, want version %d and original hash", version, hash, err, want)
				}
			}
			check(1)
			if _, err := db.ExecContext(ctx, "UPDATE users SET token_version = 7"); err != nil {
				t.Fatal(err)
			}
			if err := Migrate(ctx, db); err != nil {
				t.Fatal(err)
			}
			check(7)
			if _, err := db.ExecContext(ctx, "UPDATE users SET token_version = NULL"); err == nil {
				t.Fatal("token_version accepted NULL")
			}
		})
	}
}

func TestMigrateAddsShareCreatedAtWithoutChangingLegacyRows(t *testing.T) {
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := t.Context()
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `
ALTER TABLE download_links DROP COLUMN created_at;
ALTER TABLE file_requests DROP COLUMN created_at;
INSERT INTO users(id, username, password_hash, nickname) VALUES(1, 'owner', 'hash', 'Owner');
INSERT INTO space(id, space_name, space_path) VALUES(1, 'Space', '/space');
INSERT INTO download_links(token,snapshot,owner,space_id,path,size,expires)
  VALUES('download-token','snapshot',1,1,'file',10,unixepoch()+3600);
INSERT INTO file_requests(token,owner,space_id,root,folder,title,expires,byte_limit)
  VALUES('request-token',1,1,'/space','inbox','Request',unixepoch()+3600,10);`); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := Migrate(ctx, db); err != nil {
			t.Fatal(err)
		}
		for table, expected := range map[string]string{"download_links": "download-token", "file_requests": "request-token"} {
			var token string
			var createdAt int64
			if err := db.QueryRowContext(ctx, "SELECT token, created_at FROM "+table).Scan(&token, &createdAt); err != nil {
				t.Fatal(err)
			}
			if token != expected || createdAt != 0 {
				t.Fatalf("%s legacy row changed: token=%q created_at=%d", table, token, createdAt)
			}
		}
	}
}

func TestThumbnailRetryMigrationPreservesCacheAndRunsOnce(t *testing.T) {
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err = db.Exec(`CREATE TABLE library_thumbnails(path TEXT PRIMARY KEY,state TEXT,updated INTEGER,jpeg BLOB);
 INSERT INTO library_thumbnails VALUES ('good.mp4','ready',1,X'1234'),('retry.mp4','failed',1,NULL)`); err != nil {
		t.Fatal(err)
	}
	if err = migrateThumbnailRetries(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	var state, hex string
	if err = db.QueryRow("SELECT state,hex(jpeg) FROM library_thumbnails WHERE path='good.mp4'").Scan(&state, &hex); err != nil || state != "ready" || hex != "1234" {
		t.Fatal(state, hex, err)
	}
	var reason string
	if err = db.QueryRow("SELECT state,retry_reason FROM library_thumbnails WHERE path='retry.mp4'").Scan(&state, &reason); err != nil || state != "queued" || reason != "unknown" {
		t.Fatal(state, err)
	}
	if _, err = db.Exec("UPDATE library_thumbnails SET state='failed',attempts=3 WHERE path='retry.mp4'"); err != nil {
		t.Fatal(err)
	}
	if err = migrateThumbnailRetries(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	var attempts int
	if err = db.QueryRow("SELECT state,attempts FROM library_thumbnails WHERE path='retry.mp4'").Scan(&state, &attempts); err != nil || state != "failed" || attempts != 3 {
		t.Fatal(state, attempts, err)
	}
}
