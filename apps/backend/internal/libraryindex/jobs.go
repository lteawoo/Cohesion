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

func queue(ctx context.Context, db executor, id int64, p, version string, priority int) error {
	folder := path.Dir(p)
	if folder == "." {
		folder = ""
	}
	_, err := db.ExecContext(ctx, `INSERT INTO library_thumbnails(space_id,path,folder,version,state,priority,updated)
 SELECT id,?,?,?,'queued',?,? FROM space WHERE id=?
 ON CONFLICT(space_id,path) DO UPDATE SET
 state=CASE WHEN version!=excluded.version THEN 'queued' ELSE state END,
 jpeg=CASE WHEN version!=excluded.version THEN NULL ELSE jpeg END,
 priority=CASE WHEN version!=excluded.version THEN excluded.priority ELSE MAX(priority,excluded.priority) END,
 updated=excluded.updated, version=excluded.version
 WHERE version!=excluded.version OR (state='queued' AND priority<excluded.priority)`, p, folder, version, priority, time.Now().UnixMilli(), id)
	return err
}

func (s *Service) Thumbnail(ctx context.Context, id int64, p string, info os.FileInfo) ([]byte, string, error) {
	if info == nil || !info.Mode().IsRegular() || !visiblePath(p) || !IsVideo(p) {
		return nil, "unsupported", nil
	}
	version := fileVersion(info)
	var state string
	var jpeg []byte
	err := s.db.QueryRowContext(ctx, "SELECT state,jpeg FROM library_thumbnails WHERE space_id=? AND path=? AND version=?", id, p, version).Scan(&state, &jpeg)
	if err == nil && state != "queued" {
		return jpeg, state, nil
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, "", err
	}
	if err = queue(ctx, s.db, id, p, version, 1); err != nil {
		return nil, "", err
	}
	signal(s.work)
	return nil, "queued", nil
}

func (s *Service) Retry(ctx context.Context, id int64) error {
	_, err := s.db.ExecContext(ctx, "UPDATE library_thumbnails SET state='queued',updated=? WHERE space_id=? AND state='failed'", time.Now().UnixMilli(), id)
	if err == nil {
		signal(s.work)
	}
	return err
}

type job struct {
	id            int64
	name, version string
}

func (s *Service) next(ctx context.Context) (job, error) {
	var j job
	err := s.db.QueryRowContext(ctx, `UPDATE library_thumbnails SET state='running',updated=?
 WHERE rowid=(SELECT t.rowid FROM library_thumbnails t JOIN library_space_state s ON s.space_id=t.space_id
 WHERE t.state='queued' AND s.offline=0 AND s.root_id!='' ORDER BY t.priority DESC,t.updated,t.rowid LIMIT 1)
 RETURNING space_id,path,version`, time.Now().UnixMilli()).Scan(&j.id, &j.name, &j.version)
	return j, err
}

func (s *Service) worker(ctx context.Context) {
	if s.render == nil {
		return
	}
	tick := time.NewTicker(3 * time.Second)
	defer tick.Stop()
	for ctx.Err() == nil {
		j, err := s.next(ctx)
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
			select {
			case <-ctx.Done():
				return
			case <-s.work:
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
		case <-s.work:
		}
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
	state := "ready"
	if renderErr != nil || len(jpeg) == 0 {
		state = "failed"
		jpeg = nil
	}
	_, err = s.db.ExecContext(ctx, `UPDATE library_thumbnails SET state=?,jpeg=?,updated=?
 WHERE space_id=? AND path=? AND version=? AND state='running'`, state, jpeg, time.Now().UnixMilli(), j.id, j.name, j.version)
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
		// Permission and read errors are stable failures for this revision. A new
		// scan must not schedule an unreadable regular file in an endless loop.
		_, err = s.db.ExecContext(ctx, "UPDATE library_thumbnails SET state='failed',updated=? WHERE space_id=? AND path=? AND version=? AND state='running'", time.Now().UnixMilli(), j.id, j.name, j.version)
		return err
	}
	_, err = s.db.ExecContext(ctx, "DELETE FROM library_thumbnails WHERE space_id=? AND path=? AND version=? AND state='running'", j.id, j.name, j.version)
	s.NotifyPath(j.id, j.name)
	return err
}
