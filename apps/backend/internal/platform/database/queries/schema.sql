CREATE TABLE IF NOT EXISTS space (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    space_name      TEXT NOT NULL,
    space_path      TEXT NOT NULL,
    icon            TEXT,
    space_category  TEXT,
    quota_bytes     INTEGER,
    created_at      TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
    created_user_id TEXT,
    updated_at      TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
    updated_user_id TEXT
);

CREATE TABLE IF NOT EXISTS trash_items (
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
);

CREATE INDEX IF NOT EXISTS idx_trash_items_space_deleted_at
    ON trash_items(space_id, deleted_at DESC);

CREATE TABLE IF NOT EXISTS audit_logs (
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
);

CREATE INDEX IF NOT EXISTS idx_audit_logs_occurred_id
    ON audit_logs(occurred_at DESC, id DESC);

CREATE INDEX IF NOT EXISTS idx_audit_logs_filters
    ON audit_logs(actor, action, result, space_id);

CREATE TABLE IF NOT EXISTS archive_download_jobs (
    id       TEXT PRIMARY KEY,
    snapshot BLOB NOT NULL
);

CREATE TABLE IF NOT EXISTS upload_quota_reservations (
    id          TEXT PRIMARY KEY,
    space_id    INTEGER NOT NULL,
    delta_bytes INTEGER NOT NULL CHECK (delta_bytes > 0)
);

CREATE TABLE IF NOT EXISTS upload_staging_files (
    path      TEXT PRIMARY KEY,
    abandoned INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS upload_sessions (
    id TEXT PRIMARY KEY,
    stage_path TEXT NOT NULL,
    expires INTEGER NOT NULL,
    snapshot BLOB NOT NULL
);
CREATE INDEX IF NOT EXISTS upload_sessions_expiry ON upload_sessions(expires);
CREATE TABLE IF NOT EXISTS upload_receipts (
    id TEXT PRIMARY KEY,
    owner INTEGER NOT NULL,
    space_id INTEGER NOT NULL,
    filename TEXT NOT NULL,
    status TEXT NOT NULL,
    expires INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS users (
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    username      TEXT NOT NULL UNIQUE,
    password_hash TEXT NOT NULL,
    nickname      TEXT NOT NULL,
    role          TEXT NOT NULL DEFAULT 'user',
    created_at    TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
    updated_at    TIMESTAMP DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS user_space_permissions (
    user_id     INTEGER NOT NULL,
    space_id    INTEGER NOT NULL,
    permission  TEXT NOT NULL,
    created_at  TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
    updated_at  TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (user_id, space_id),
    CHECK (permission IN ('read', 'write', 'manage')),
    FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE,
    FOREIGN KEY (space_id) REFERENCES space(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS file_search_index (
    folded_name TEXT NOT NULL DEFAULT '',
    space_id    INTEGER NOT NULL,
    path        TEXT NOT NULL,
    name        TEXT NOT NULL,
    parent_path TEXT NOT NULL DEFAULT '',
    is_dir      INTEGER NOT NULL DEFAULT 0,
    size        INTEGER NOT NULL DEFAULT 0,
    mod_time    TIMESTAMP NOT NULL,
    PRIMARY KEY (space_id, path),
    FOREIGN KEY (space_id) REFERENCES space(id) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS idx_file_search_index_name
    ON file_search_index(name);

CREATE INDEX IF NOT EXISTS idx_file_search_index_space_name
    ON file_search_index(space_id, name);

CREATE TABLE IF NOT EXISTS file_search_index_state (
    space_id         INTEGER PRIMARY KEY,
    dirty            INTEGER NOT NULL DEFAULT 1,
    last_indexed_at  TIMESTAMP,
    last_error       TEXT,
    updated_at       TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (space_id) REFERENCES space(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS roles (
    name         TEXT PRIMARY KEY,
    description  TEXT,
    is_system    INTEGER NOT NULL DEFAULT 0,
    created_at   TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
    updated_at   TIMESTAMP DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS permissions (
    key          TEXT PRIMARY KEY,
    description  TEXT NOT NULL,
    created_at   TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
    updated_at   TIMESTAMP DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS role_permissions (
    role_name      TEXT NOT NULL,
    permission_key TEXT NOT NULL,
    created_at     TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
    updated_at     TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (role_name, permission_key),
    FOREIGN KEY (role_name) REFERENCES roles(name) ON DELETE CASCADE,
    FOREIGN KEY (permission_key) REFERENCES permissions(key) ON DELETE CASCADE
);

INSERT OR IGNORE INTO permissions(key, description) VALUES
('account.read', '계정 목록/조회'),
('account.write', '계정 생성/수정/삭제'),
('profile.read', '내 프로필 조회'),
('profile.write', '내 프로필 수정'),
('server.config.read', '서버 설정 조회'),
('server.config.write', '서버 설정 변경/재시작'),
('space.read', 'Space 조회'),
('space.write', 'Space 생성/삭제'),
('file.read', '파일 조회/다운로드'),
('file.write', '파일 업로드/수정/이동/삭제');

-- Seed grants when a built-in role is first created. Reopening the database
-- must preserve the permissions an operator selected for an existing role.
CREATE TRIGGER IF NOT EXISTS seed_builtin_role_permissions
AFTER INSERT ON roles WHEN NEW.name IN ('admin', 'user') AND NEW.is_system = 1
BEGIN
    INSERT INTO role_permissions(role_name, permission_key)
    SELECT NEW.name, key FROM permissions
    WHERE (NEW.name = 'admin' AND key IN ('account.read', 'account.write', 'profile.read', 'profile.write',
           'server.config.read', 'server.config.write', 'space.read', 'space.write', 'file.read', 'file.write'))
       OR (NEW.name = 'user' AND key IN ('profile.read', 'profile.write', 'space.read', 'file.read', 'file.write'));
END;

INSERT OR IGNORE INTO roles(name, description, is_system) VALUES
('admin', '관리자', 1),
('user', '일반 사용자', 1);

-- Older installations have no foreign key on users.role. Enforce both sides
-- without rebuilding the users table and all of its dependents.
CREATE TRIGGER IF NOT EXISTS users_require_role_insert BEFORE INSERT ON users
WHEN NOT EXISTS (SELECT 1 FROM roles WHERE name = NEW.role)
BEGIN SELECT RAISE(ABORT, 'Role does not exist'); END;

CREATE TRIGGER IF NOT EXISTS users_require_role_update BEFORE UPDATE OF role ON users
WHEN NOT EXISTS (SELECT 1 FROM roles WHERE name = NEW.role)
BEGIN SELECT RAISE(ABORT, 'Role does not exist'); END;

CREATE TRIGGER IF NOT EXISTS roles_keep_assigned BEFORE DELETE ON roles
WHEN EXISTS (SELECT 1 FROM users WHERE role = OLD.name)
BEGIN SELECT RAISE(ABORT, 'Role is assigned to users and cannot be deleted'); END;
