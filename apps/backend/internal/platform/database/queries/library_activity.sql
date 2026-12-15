CREATE INDEX IF NOT EXISTS library_space_dispatch ON library_thumbnails(space_id,priority DESC,next_attempt,updated) WHERE state='queued';
CREATE INDEX IF NOT EXISTS library_thumbnail_dispatch ON library_thumbnails(priority DESC,next_attempt,updated) WHERE state='queued';
-- Finished rows describe work actually performed. An unfinished thumbnail row
-- owns all pending/running files for that folder, including work after restart.
DROP INDEX IF EXISTS library_processing_counts;
CREATE INDEX IF NOT EXISTS library_processing_counts_v2 ON library_thumbnails(space_id,state,retry_reason,next_attempt,updated)
    WHERE state IN ('queued','running','failed');
CREATE INDEX IF NOT EXISTS library_processing_failures ON library_thumbnails(space_id,path)
    WHERE state='failed' OR retry_reason IS NOT NULL;

CREATE TABLE IF NOT EXISTS library_activity (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    space_id INTEGER NOT NULL REFERENCES space(id) ON DELETE CASCADE,
    kind TEXT NOT NULL,
    scope TEXT NOT NULL DEFAULT '',
    token TEXT NOT NULL DEFAULT '',
    started INTEGER NOT NULL,
    finished INTEGER,
    finished_order INTEGER NOT NULL DEFAULT 0,
    total INTEGER NOT NULL DEFAULT 0,
    completed INTEGER NOT NULL DEFAULT 0,
    failed INTEGER NOT NULL DEFAULT 0,
    discovered INTEGER NOT NULL DEFAULT 0
);
CREATE UNIQUE INDEX IF NOT EXISTS library_thumbnail_batch ON library_activity(space_id,scope) WHERE kind='thumbnail' AND finished IS NULL;
CREATE INDEX IF NOT EXISTS library_activity_recent ON library_activity(space_id,finished DESC,finished_order DESC);
CREATE INDEX IF NOT EXISTS library_activity_expiry ON library_activity(finished,finished_order) WHERE finished IS NOT NULL;
CREATE TABLE IF NOT EXISTS library_activity_failures (
    activity_id INTEGER NOT NULL REFERENCES library_activity(id) ON DELETE CASCADE,
    path TEXT NOT NULL,
    reason TEXT NOT NULL DEFAULT 'unknown',
    PRIMARY KEY(activity_id,path)
);
CREATE TRIGGER IF NOT EXISTS library_activity_remove_failures AFTER DELETE ON library_activity BEGIN
    DELETE FROM library_activity_failures WHERE activity_id=OLD.id;
END;
CREATE TABLE IF NOT EXISTS library_preview_revision (
    space_id INTEGER PRIMARY KEY REFERENCES space(id) ON DELETE CASCADE,
    revision INTEGER NOT NULL
);

-- Adopt pending work from older installations; existing cache entries do not
-- constitute a completed batch. The partial unique index makes this idempotent.
INSERT OR IGNORE INTO library_activity(space_id,kind,scope,started,total)
SELECT space_id,'thumbnail',folder,
       MIN(updated),COUNT(*) FROM library_thumbnails WHERE state IN ('queued','running') GROUP BY space_id,folder;

CREATE TRIGGER IF NOT EXISTS library_activity_enqueue AFTER INSERT ON library_thumbnails
WHEN NEW.state='queued' BEGIN
    INSERT INTO library_activity(space_id,kind,scope,started,total) VALUES(NEW.space_id,'thumbnail',NEW.folder,NEW.updated,1)
    ON CONFLICT(space_id,scope) WHERE kind='thumbnail' AND finished IS NULL DO UPDATE SET total=total+1;
END;
CREATE TRIGGER IF NOT EXISTS library_activity_requeue AFTER UPDATE OF state ON library_thumbnails
WHEN NEW.state='queued' AND OLD.state IN ('ready','failed') BEGIN
    INSERT INTO library_activity(space_id,kind,scope,started,total) VALUES(NEW.space_id,'thumbnail',NEW.folder,NEW.updated,1)
    ON CONFLICT(space_id,scope) WHERE kind='thumbnail' AND finished IS NULL DO UPDATE SET total=total+1;
END;
DROP TRIGGER IF EXISTS library_activity_rendered;
CREATE TRIGGER library_activity_rendered AFTER UPDATE OF state ON library_thumbnails
WHEN OLD.state='running' AND NEW.state IN ('ready','failed') BEGIN
    INSERT INTO library_activity_failures(activity_id,path,reason)
    SELECT id,NEW.path,NEW.failure_reason FROM library_activity a WHERE a.space_id=NEW.space_id AND a.scope=NEW.folder AND a.kind='thumbnail'
        AND a.finished IS NULL AND NEW.state='failed'
        AND ((SELECT COUNT(*) FROM library_activity_failures f WHERE f.activity_id=a.id)<5
             OR EXISTS (SELECT 1 FROM library_activity_failures f WHERE f.activity_id=a.id AND f.path=NEW.path))
    ON CONFLICT(activity_id,path) DO UPDATE SET reason=excluded.reason;
    UPDATE library_activity SET completed=completed+(NEW.state='ready'),failed=failed+(NEW.state='failed')
    WHERE space_id=NEW.space_id AND scope=NEW.folder AND kind='thumbnail' AND finished IS NULL;
    INSERT INTO library_preview_revision(space_id,revision) SELECT NEW.space_id,1 WHERE NEW.state='ready'
    ON CONFLICT(space_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER IF NOT EXISTS library_activity_drop_pending AFTER DELETE ON library_thumbnails
WHEN OLD.state IN ('queued','running') BEGIN
    UPDATE library_activity SET total=total-1 WHERE space_id=OLD.space_id AND scope=OLD.folder AND kind='thumbnail' AND finished IS NULL;
END;
CREATE TRIGGER IF NOT EXISTS library_activity_settle AFTER UPDATE OF total,completed,failed ON library_activity
WHEN NEW.kind='thumbnail' AND NEW.finished IS NULL AND NEW.completed+NEW.failed=NEW.total BEGIN
    DELETE FROM library_activity WHERE id=NEW.id AND total=0;
    UPDATE library_activity SET finished=CAST(unixepoch('subsec')*1000 AS INTEGER) WHERE id=NEW.id;
END;

CREATE TRIGGER IF NOT EXISTS library_activity_prune_finished AFTER UPDATE OF finished ON library_activity
WHEN NEW.finished IS NOT NULL BEGIN
    -- Batches can finish in a different order than they started in the same millisecond.
    UPDATE library_activity SET finished_order=(SELECT MAX(finished_order)+1 FROM library_activity WHERE finished=NEW.finished)
        WHERE id=NEW.id;
    DELETE FROM library_activity WHERE finished < (unixepoch()-3600)*1000;
    DELETE FROM library_activity WHERE id IN (SELECT id FROM library_activity
        WHERE space_id=NEW.space_id AND finished IS NOT NULL ORDER BY finished DESC,finished_order DESC LIMIT -1 OFFSET 20);
END;
CREATE TRIGGER IF NOT EXISTS library_activity_prune_scan AFTER INSERT ON library_activity
WHEN NEW.finished IS NOT NULL BEGIN
    -- Batches can finish in a different order than they started in the same millisecond.
    UPDATE library_activity SET finished_order=(SELECT MAX(finished_order)+1 FROM library_activity WHERE finished=NEW.finished)
        WHERE id=NEW.id;
    DELETE FROM library_activity WHERE finished < (unixepoch()-3600)*1000;
    DELETE FROM library_activity WHERE id IN (SELECT id FROM library_activity
        WHERE space_id=NEW.space_id AND finished IS NOT NULL ORDER BY finished DESC,finished_order DESC LIMIT -1 OFFSET 20);
END;
CREATE TRIGGER IF NOT EXISTS library_activity_space_removed AFTER DELETE ON space BEGIN
    DELETE FROM library_activity WHERE space_id=OLD.id;
    DELETE FROM library_preview_revision WHERE space_id=OLD.id;
END;

DELETE FROM library_activity WHERE finished < (unixepoch()-3600)*1000;
