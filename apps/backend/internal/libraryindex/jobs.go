package libraryindex

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"os"
	"path"
	"time"

	"taeu.kr/cohesion/internal/protocolfs"
)

type executor interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

// ErrNoCover records a completed inspection with no displayable artwork.
var ErrNoCover = errors.New("no embedded cover")

// A decoding failure known to be permanent for this revision does not consume retries.
var ErrUnsupportedThumbnail = errors.New("unsupported thumbnail")

func queue(ctx context.Context, db executor, id int64, p, version string) error {
	folder := path.Dir(p)
	if folder == "." {
		folder = ""
	}
	now := time.Now().UnixMilli()
	_, err := db.ExecContext(ctx, `INSERT INTO library_thumbnails(space_id,path,folder,version,state,updated,next_attempt)
 SELECT id,?,?,?,'queued',?,? FROM space WHERE id=?
 ON CONFLICT(space_id,path) DO UPDATE SET state='queued',priority=0,poster_revision=0,jpeg=NULL,retry_reason=CASE WHEN state='failed' THEN failure_reason ELSE retry_reason END,failure_reason='unknown',attempts=0,next_attempt=excluded.next_attempt,
 updated=excluded.updated,version=excluded.version WHERE version!=excluded.version`, p, folder, version, now, now, id)
	return err
}

func MatchesFileVersion(info os.FileInfo, version string) bool {
	source := fileVersion(info)
	return previewToken(source) == version || posterToken(source, 1) == version
}

func (s *Service) Thumbnail(ctx context.Context, id int64, p string, info os.FileInfo) ([]byte, string, error) {
	if info == nil || !info.Mode().IsRegular() || !visiblePath(p) || !CanThumbnail(p) {
		return nil, "unsupported", nil
	}
	var state string
	var jpeg []byte
	err := s.db.QueryRowContext(ctx, "SELECT state,jpeg FROM library_thumbnails WHERE space_id=? AND path=? AND version=?", id, p, fileVersion(info)).Scan(&state, &jpeg)
	if errors.Is(err, sql.ErrNoRows) {
		policy, e := s.policy(ctx, id)
		if e != nil {
			return nil, "", e
		}
		if !policy.Thumbnails || policy.excludes(p, false) {
			return nil, "unsupported", nil
		}
		// Discovery runs on adds, filesystem notifications and periodic reconciliation.
		return nil, "pending", nil
	}
	if len(jpeg) > 0 {
		state = "ready"
	} else if state == "ready" {
		state = "unsupported"
	}
	return jpeg, state, err
}

const requeueFailed = `UPDATE library_thumbnails SET state='queued',retry_reason=failure_reason,failure_reason='unknown',attempts=0,next_attempt=0,updated=? WHERE state='failed'`

func (s *Service) Retry(ctx context.Context, id int64) error {
	_, err := s.db.ExecContext(ctx, requeueFailed+" AND space_id=?", time.Now().UnixMilli(), id)
	if err == nil {
		s.wakeWorkers()
	}
	return err
}

type job struct {
	id            int64
	name, version string
	attempts      int
}

// Broadcast to all eligible slots, including workers sleeping on a delayed retry.
func (s *Service) wakeWorkers() {
	s.mu.Lock()
	close(s.work)
	s.work = make(chan struct{})
	s.mu.Unlock()
}
func (s *Service) wakeChannel() <-chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.work
}
func (s *Service) next(ctx context.Context) (job, error) { return s.nextSlot(ctx, 0) }

// Sort only the next eligible row from each space, not the full queue.
func (s *Service) nextSlot(ctx context.Context, slot int) (job, error) {
	var j job
	now := time.Now().UnixMilli()
	err := s.db.QueryRowContext(ctx, `UPDATE library_thumbnails SET state='running',updated=?
 WHERE ? < (SELECT slots FROM library_workers WHERE id=1) AND rowid=(
 SELECT t.rowid FROM library_space_state s
 LEFT JOIN library_policy p ON p.space_id=s.space_id
 CROSS JOIN library_thumbnails t ON t.rowid=(
   SELECT q.rowid FROM library_thumbnails q WHERE q.space_id=s.space_id AND q.state='queued' AND q.next_attempt<=?
   ORDER BY q.priority DESC,q.next_attempt,q.updated,q.rowid LIMIT 1)
 WHERE s.offline=0 AND s.root_id!='' AND COALESCE(p.paused,0)=0
 ORDER BY COALESCE(p.priority,0) DESC,t.priority DESC,t.next_attempt,t.updated,t.rowid LIMIT 1)
 RETURNING space_id,path,version,attempts`, now, slot, now).Scan(&j.id, &j.name, &j.version, &j.attempts)
	return j, err
}

func (s *Service) worker(ctx context.Context, slot int) {
	if s.render == nil {
		return
	}
	tick := time.NewTicker(3 * time.Second)
	defer tick.Stop()
	for ctx.Err() == nil {
		wake := s.wakeChannel()
		j, err := s.nextSlot(ctx, slot)
		if err == nil {
			err = s.process(ctx, j)
			if err != nil {
				cleanup, cancel := context.WithTimeout(context.Background(), 3*time.Second)
				_, resetErr := s.db.ExecContext(cleanup, "UPDATE library_thumbnails SET state='queued' WHERE space_id=? AND path=? AND version=? AND state='running'", j.id, j.name, j.version)
				cancel()
				if resetErr != nil {
					slog.Warn("could not return interrupted thumbnail to queue", "error", resetErr)
				}
			}
		}
		if err == nil {
			continue
		}
		if errors.Is(err, sql.ErrNoRows) {
			err = s.waitForSlot(ctx, slot, wake)
			if err == nil {
				continue
			}
		}
		if ctx.Err() == nil {
			slog.Warn("thumbnail queue", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		case <-wake:
		}
	}
}

// A completely idle queue sleeps until a scan. A persisted retry supplies its
// own wake-up time even when the filesystem has no further changes.
func (s *Service) waitForWork(ctx context.Context) error {
	return s.waitForSlot(ctx, 0, s.wakeChannel())
}
func (s *Service) waitForSlot(ctx context.Context, slot int, changed <-chan struct{}) error {
	var due sql.NullInt64
	if err := s.db.QueryRowContext(ctx, `SELECT MIN(t.next_attempt) FROM library_thumbnails t
 JOIN library_space_state s ON s.space_id=t.space_id
 LEFT JOIN library_policy p ON p.space_id=t.space_id WHERE t.state='queued' AND s.offline=0 AND s.root_id!='' AND COALESCE(p.paused,0)=0 AND ?<(SELECT slots FROM library_workers WHERE id=1)`, slot).Scan(&due); err != nil {
		return err
	}
	var wake <-chan time.Time
	if due.Valid {
		timer := time.NewTimer(time.Until(time.UnixMilli(due.Int64)))
		defer timer.Stop()
		wake = timer.C
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-changed:
		return nil
	case <-wake:
		return nil
	}
}

// openFile pins the directory and checks the file identity before decoding.
func (s *Service) openFile(ctx context.Context, j job, dir string) (*os.File, error) {
	root, err := s.openRoot(ctx, j.id, dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	src, err := protocolfs.Resolve(dir, j.name)
	if err != nil {
		return nil, err
	}
	defer src.Dir.Close()
	f, err := src.Open(os.O_RDONLY, 0)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err == nil && (!info.Mode().IsRegular() || fileVersion(info) != j.version) {
		err = os.ErrNotExist
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

func (s *Service) process(ctx context.Context, j job) error {
	var dir string
	if err := s.db.QueryRowContext(ctx, "SELECT space_path FROM space WHERE id=?", j.id).Scan(&dir); err != nil {
		return err
	}
	f, err := s.openFile(ctx, j, dir)
	if err != nil {
		return s.stale(ctx, j, dir, err)
	}
	jpeg, renderErr := s.render(ctx, f)
	f.Close()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	again, err := s.openFile(ctx, j, dir)
	if err != nil {
		return s.stale(ctx, j, dir, err)
	}
	again.Close()
	if errors.Is(renderErr, ErrNoCover) {
		jpeg = nil
	} else if renderErr != nil || len(jpeg) == 0 {
		return s.fail(ctx, j, renderErr)
	}
	result, err := s.db.ExecContext(ctx, `UPDATE library_thumbnails SET state='ready',priority=0,poster_revision=?,retry_reason=NULL,failure_reason='unknown',jpeg=NULLIF(?,X''),updated=?,attempts=0,next_attempt=0
 WHERE space_id=? AND path=? AND version=? AND state='running'`, IsVideo(j.name), jpeg, time.Now().UnixMilli(), j.id, j.name, j.version)
	if err == nil {
		s.trackResult(j.id, result, true)
	}
	return err
}

// Retry transient errors after 5 and 30 seconds. Persist both the count and due
// time, so restarting the server neither reopens exhausted jobs nor skips a delay.
func (s *Service) fail(ctx context.Context, j job, cause error) error {
	delays := [...]time.Duration{5 * time.Second, 30 * time.Second}
	now := time.Now()
	state := "failed"
	var due int64
	reason := thumbnailFailure(cause)
	if j.attempts < len(delays) && reason.retryable() && !errors.Is(cause, ErrUnsupportedThumbnail) {
		reason = FailureUnknown
		state = "queued"
		due = now.Add(delays[j.attempts]).UnixMilli()
	}
	result, err := s.db.ExecContext(ctx, `UPDATE library_thumbnails SET state=?,retry_reason=CASE WHEN ?='failed' THEN NULL ELSE retry_reason END,failure_reason=?,attempts=attempts+1,next_attempt=?,updated=?
 WHERE space_id=? AND path=? AND version=? AND state='running'`, state, state, string(reason), due, now.UnixMilli(), j.id, j.name, j.version)
	if err == nil {
		s.trackResult(j.id, result, state == "failed")
	}
	return err
}
func (s *Service) stale(ctx context.Context, j job, dir string, cause error) error {
	root, err := s.openRoot(ctx, j.id, dir)
	if err != nil {
		if _, err = s.db.ExecContext(ctx, "UPDATE library_space_state SET offline=1 WHERE space_id=?", j.id); err != nil {
			return err
		}
		_, err = s.db.ExecContext(ctx, "UPDATE library_thumbnails SET state='queued' WHERE space_id=? AND path=? AND version=? AND state='running'", j.id, j.name, j.version)
		return err
	}
	root.Close()
	if !errors.Is(cause, os.ErrNotExist) {
		return s.fail(ctx, j, cause)
	}
	_, err = s.db.ExecContext(ctx, "DELETE FROM library_thumbnails WHERE space_id=? AND path=? AND version=? AND state='running'", j.id, j.name, j.version)
	s.NotifyPath(j.id, j.name)
	return err
}
