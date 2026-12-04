CREATE TABLE IF NOT EXISTS library_favorites (
    user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    space_id INTEGER NOT NULL REFERENCES space(id) ON DELETE CASCADE,
    path TEXT NOT NULL,
    is_dir INTEGER NOT NULL,
    pinned_at INTEGER NOT NULL,
    PRIMARY KEY (user_id, space_id, path)
);
CREATE INDEX IF NOT EXISTS library_favorites_path ON library_favorites(space_id, path);
CREATE TRIGGER IF NOT EXISTS library_favorites_user_delete AFTER DELETE ON users BEGIN
    DELETE FROM library_favorites WHERE user_id=OLD.id;
END;
CREATE TRIGGER IF NOT EXISTS library_favorites_space_delete AFTER DELETE ON space BEGIN
    DELETE FROM library_favorites WHERE space_id=OLD.id;
END;
