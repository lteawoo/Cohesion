CREATE TABLE share_history (
    kind TEXT NOT NULL CHECK (kind IN ('download', 'request')),
    share_id INTEGER NOT NULL,
    owner INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    space_id INTEGER NOT NULL REFERENCES space(id) ON DELETE CASCADE,
    space_name TEXT NOT NULL,
    name TEXT NOT NULL,
    item_count INTEGER NOT NULL,
    byte_count INTEGER NOT NULL,
    closed_at INTEGER NOT NULL,
    reason TEXT NOT NULL CHECK (reason IN ('revoked', 'expired')),
    PRIMARY KEY (kind, share_id)
);
CREATE INDEX share_history_owner_closed ON share_history(owner, closed_at DESC);
CREATE INDEX share_history_closed ON share_history(closed_at);
CREATE INDEX download_links_owner_expires ON download_links(owner, expires);
CREATE INDEX file_requests_expires ON file_requests(expires) WHERE closed=0;
CREATE INDEX file_requests_owner_expires ON file_requests(owner, expires) WHERE closed=0;
