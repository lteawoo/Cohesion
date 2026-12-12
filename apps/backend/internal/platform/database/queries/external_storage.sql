CREATE TABLE IF NOT EXISTS external_storage_connections (
    id INTEGER PRIMARY KEY,
    kind TEXT NOT NULL,
    name TEXT NOT NULL,
    host TEXT NOT NULL DEFAULT '',
    share_name TEXT NOT NULL DEFAULT '',
    username TEXT NOT NULL DEFAULT '',
    domain TEXT NOT NULL DEFAULT '',
    secret BLOB NOT NULL,
    paused INTEGER NOT NULL DEFAULT 0 CHECK (paused IN (0, 1)),
    last_success INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS external_space_sources (
    space_id INTEGER PRIMARY KEY REFERENCES space(id) ON DELETE CASCADE,
    connection_id INTEGER NOT NULL REFERENCES external_storage_connections(id) ON DELETE RESTRICT,
    root TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS external_space_sources_connection ON external_space_sources(connection_id);

CREATE TABLE IF NOT EXISTS external_storage_google_oauth (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    client_id TEXT NOT NULL,
    client_secret BLOB NOT NULL,
    callback_url TEXT NOT NULL
);
