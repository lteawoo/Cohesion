CREATE TABLE IF NOT EXISTS library_policy (
    space_id INTEGER PRIMARY KEY REFERENCES space(id) ON DELETE CASCADE,
    version INTEGER NOT NULL,
    settings TEXT NOT NULL,
    paused INTEGER NOT NULL,
    priority INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS library_workers (
    id INTEGER PRIMARY KEY CHECK(id=1),
    slots INTEGER NOT NULL CHECK(slots BETWEEN 1 AND 4)
);
INSERT OR IGNORE INTO library_workers(id,slots) VALUES(1,1);

CREATE TABLE IF NOT EXISTS library_scan_history (
    id INTEGER PRIMARY KEY,
    space_id INTEGER NOT NULL REFERENCES space(id) ON DELETE CASCADE,
    finished INTEGER NOT NULL,
    summary TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS library_history_space ON library_scan_history(space_id,id DESC);
CREATE INDEX IF NOT EXISTS library_history_expiry ON library_scan_history(finished);
