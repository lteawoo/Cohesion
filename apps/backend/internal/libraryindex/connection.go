package libraryindex

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"

	"taeu.kr/cohesion/internal/platform/fsops"
)

// Keep unavailable-root semantics for all existing readers.
var errRootChanged = fmt.Errorf("storage identity changed: %w", os.ErrNotExist)
var errStaleConnection = errors.New("storage confirmation is stale")

// A confirmation covers both sides of the replacement, including the configured path.
func (s *Service) connection(ctx context.Context, id int64, path string) (bound, actual, token string, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT root_id FROM library_space_state l JOIN space s ON s.id=l.space_id
 WHERE s.id=? AND s.space_path=? AND l.offline=1 AND l.root_id<>''`, id, path).Scan(&bound)
	if err != nil {
		return
	}
	if s.excludes != nil {
		var blocked bool
		blocked, err = s.excludes(path)
		if err != nil {
			return
		}
		if blocked {
			err = os.ErrPermission
			return
		}
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		return
	}
	defer root.Close()
	actual, err = fsops.DirectoryID(root)
	if err != nil {
		return
	}
	if actual == bound || actual == "" {
		err = errStaleConnection
		return
	}
	token = fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%d:%q:%q:%q", id, path, bound, actual))))
	return
}

func (s *Service) ConnectionToken(ctx context.Context, id int64, path string) (string, error) {
	_, _, token, err := s.connection(ctx, id, path)
	return token, err
}

func (s *Service) Reconnect(ctx context.Context, id int64, path, confirmation string) error {
	bound, actual, token, err := s.connection(ctx, id, path)
	if err != nil {
		return err
	}
	if token != confirmation {
		return errStaleConnection
	}
	// Only a complete scan can bring the space online again.
	result, err := s.db.ExecContext(ctx, `UPDATE library_space_state SET root_id=?
 WHERE space_id=? AND offline=1 AND root_id=? AND EXISTS(SELECT 1 FROM space WHERE id=? AND space_path=?)`, actual, id, bound, id, path)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return errStaleConnection
	}
	s.Notify(id)
	return nil
}
