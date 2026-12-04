CREATE TABLE IF NOT EXISTS library_progress (
    user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    space_id INTEGER NOT NULL REFERENCES space(id) ON DELETE CASCADE,
    path TEXT NOT NULL,
    folded_path TEXT NOT NULL,
    version TEXT NOT NULL,
    kind TEXT NOT NULL CHECK(kind IN ('video', 'page')),
    position REAL NOT NULL,
    total REAL NOT NULL CHECK(position > 0 AND position <= total),
    PRIMARY KEY (user_id, space_id, path)
);
CREATE INDEX IF NOT EXISTS library_progress_lookup ON library_progress(user_id, space_id, folded_path);
CREATE INDEX IF NOT EXISTS library_progress_path ON library_progress(space_id, path);
CREATE TRIGGER IF NOT EXISTS library_progress_user_delete AFTER DELETE ON users BEGIN
    DELETE FROM library_progress WHERE user_id=OLD.id;
END;
CREATE TRIGGER IF NOT EXISTS library_progress_space_delete AFTER DELETE ON space BEGIN
    DELETE FROM library_progress WHERE space_id=OLD.id;
END;
