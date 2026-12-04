CREATE TABLE IF NOT EXISTS library_space_state (
    space_id INTEGER PRIMARY KEY REFERENCES space(id) ON DELETE CASCADE,
    root_id TEXT NOT NULL DEFAULT '',
    offline INTEGER NOT NULL DEFAULT 0,
    revision INTEGER NOT NULL DEFAULT 0
);

-- Absence of this singleton identifies the first run with classified diagnostics.
CREATE TABLE IF NOT EXISTS library_thumbnail_tools (
    id INTEGER PRIMARY KEY CHECK(id=1),
    signature TEXT NOT NULL
);

-- One current thumbnail per file. The version guard prevents an old render
-- from publishing a frame after the file has been replaced or removed.
CREATE TABLE IF NOT EXISTS library_thumbnails (
    space_id INTEGER NOT NULL REFERENCES space(id) ON DELETE CASCADE,
    path TEXT NOT NULL,
    folder TEXT NOT NULL,
    version TEXT NOT NULL,
    state TEXT NOT NULL CHECK(state IN ('queued','running','ready','failed')),
    attempts INTEGER NOT NULL DEFAULT 0,
    next_attempt INTEGER NOT NULL DEFAULT 0,
    poster_revision INTEGER NOT NULL DEFAULT 0,
    priority INTEGER NOT NULL DEFAULT 0,
    updated INTEGER NOT NULL DEFAULT 0,
    jpeg BLOB,
    failure_reason TEXT NOT NULL DEFAULT 'unknown',
    retry_reason TEXT,
    PRIMARY KEY (space_id,path)
);
CREATE INDEX IF NOT EXISTS library_thumbnail_queue ON library_thumbnails(state,priority DESC,updated);
CREATE INDEX IF NOT EXISTS library_thumbnail_folder ON library_thumbnails(space_id,folder,state,updated);
-- Older installations may have foreign keys disabled on individual pooled connections.
CREATE TRIGGER IF NOT EXISTS library_space_delete AFTER DELETE ON space BEGIN
    DELETE FROM library_space_state WHERE space_id=OLD.id;
    DELETE FROM library_thumbnails WHERE space_id=OLD.id;
END;
