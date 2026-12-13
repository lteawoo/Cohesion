package libraryindex

import (
	"context"
	"time"
)

// RefreshThumbnailTools runs before workers start. An empty signature means the
// decoder is unavailable. The first call also reclassifies failures from releases
// that stored no reason. Subsequent runs retry tool-related failures only when
// a decoder has appeared or changed.
func (s *Service) RefreshThumbnailTools(ctx context.Context, signature string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Reserve the write lock before deciding which jobs belong to this transition.
	res, err := tx.ExecContext(ctx, "INSERT INTO library_thumbnail_tools(id,signature) VALUES(1,?) ON CONFLICT(id) DO NOTHING", signature)
	if err != nil {
		return err
	}
	inserted, err := res.RowsAffected()
	if err != nil {
		return err
	}
	changed := inserted != 0
	if !changed {
		res, err = tx.ExecContext(ctx, "UPDATE library_thumbnail_tools SET signature=? WHERE id=1 AND signature<>?", signature, signature)
		if err != nil {
			return err
		}
		rows, err := res.RowsAffected()
		if err != nil {
			return err
		}
		changed = rows != 0
	}
	now := time.Now().UnixMilli()
	if inserted != 0 {
		if _, err = tx.ExecContext(ctx, requeueFailed+" AND failure_reason=?", now, string(FailureUnknown)); err != nil {
			return err
		}
	}
	if changed && signature != "" {
		if _, err = tx.ExecContext(ctx, requeueFailed+" AND failure_reason IN (?,?)", now, string(FailureToolMissing), string(FailureToolIncompatible)); err != nil {
			return err
		}
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	if changed {
		s.wakeWorkers()
	}
	return nil
}
