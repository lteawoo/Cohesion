-- The first complete scan after installation or upgrade establishes the baseline.
CREATE TABLE IF NOT EXISTS library_recent_baselines (
    space_id INTEGER PRIMARY KEY REFERENCES space(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS library_recent_added (
    space_id INTEGER NOT NULL REFERENCES space(id) ON DELETE CASCADE,
    path TEXT NOT NULL,
    event_time INTEGER NOT NULL,
    PRIMARY KEY (space_id, path)
);
CREATE INDEX IF NOT EXISTS library_recent_added_time ON library_recent_added(space_id, event_time DESC);

CREATE TABLE IF NOT EXISTS library_recent_opened (
    user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    space_id INTEGER NOT NULL REFERENCES space(id) ON DELETE CASCADE,
    path TEXT NOT NULL,
    event_time INTEGER NOT NULL,
    PRIMARY KEY (user_id, space_id, path)
);
CREATE INDEX IF NOT EXISTS library_recent_opened_time ON library_recent_opened(user_id, event_time DESC);
CREATE INDEX IF NOT EXISTS library_recent_opened_path ON library_recent_opened(space_id, path);

CREATE TRIGGER IF NOT EXISTS library_recent_user_delete AFTER DELETE ON users BEGIN
    DELETE FROM library_recent_opened WHERE user_id=OLD.id;
END;

CREATE TRIGGER IF NOT EXISTS library_recent_space_delete AFTER DELETE ON space BEGIN
    DELETE FROM library_recent_baselines WHERE space_id=OLD.id;
    DELETE FROM library_recent_added WHERE space_id=OLD.id;
    DELETE FROM library_recent_opened WHERE space_id=OLD.id;
END;
