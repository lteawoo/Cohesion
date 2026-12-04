package libraryindex

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"path"
	"time"

	"taeu.kr/cohesion/internal/protocolfs"
)

type Favorite struct {
	SpaceID  int64
	Path     string
	IsDir    bool
	PinnedAt int64
}

// FavoriteRootAvailable uses the indexer's volume binding before showing entries
// or treating a missing child as a deletion. A disconnected mount may still exist as an empty directory.
func (s *Service) FavoriteRootAvailable(ctx context.Context, spaceID int64, root string) error {
	dir, err := s.openRoot(ctx, spaceID, root)
	if err != nil {
		return err
	}
	return dir.Close()
}

func (s *Service) Favorites(ctx context.Context, userID int64, spaceIDs []int64) ([]Favorite, error) {
	allowed, err := json.Marshal(spaceIDs)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT space_id,path,is_dir,pinned_at FROM library_favorites
WHERE user_id=? AND space_id IN (SELECT value FROM json_each(?))
ORDER BY pinned_at DESC,space_id,path`, userID, string(allowed))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var pins []Favorite
	for rows.Next() {
		var pin Favorite
		if err := rows.Scan(&pin.SpaceID, &pin.Path, &pin.IsDir, &pin.PinnedAt); err != nil {
			return nil, err
		}
		pins = append(pins, pin)
	}
	return pins, rows.Err()
}

func (s *Service) PinFavorite(ctx context.Context, userID, spaceID int64, path string, isDir bool) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO library_favorites(user_id,space_id,path,is_dir,pinned_at) VALUES(?,?,?,?,?)
ON CONFLICT(user_id,space_id,path) DO UPDATE SET is_dir=excluded.is_dir,pinned_at=excluded.pinned_at WHERE is_dir<>excluded.is_dir`, userID, spaceID, path, isDir, time.Now().UnixNano())
	return err
}

func (s *Service) UnpinFavorite(ctx context.Context, userID, spaceID int64, path string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM library_favorites WHERE user_id=? AND space_id=? AND path=?`, userID, spaceID, path)
	return err
}

func (s *Service) ForgetStaleFavorite(ctx context.Context, userID int64, pin Favorite) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM library_favorites WHERE user_id=? AND space_id=? AND path=? AND pinned_at=?`, userID, pin.SpaceID, pin.Path, pin.PinnedAt)
	return err
}

// SetFavoriteWriteLock binds reconciliation to the mutation lock used for web
// and protocol moves. Configure it before starting the indexer.
func (s *Service) SetFavoriteWriteLock(lock func(int64, int64) func()) {
	s.lockFavoriteWrites = lock
}

func (s *Service) reconcileFavorites(ctx context.Context, spaceID int64, dir string) error {
	rows, err := s.db.QueryContext(ctx, `SELECT DISTINCT p.path, p.is_dir FROM library_favorites p
LEFT JOIN file_search_index i ON i.space_id=p.space_id AND i.path=p.path
WHERE p.space_id=? AND p.path<>'' AND (i.path IS NULL OR i.is_dir<>p.is_dir)`, spaceID)
	if err != nil {
		return err
	}
	var candidates []Favorite
	for rows.Next() {
		var p Favorite
		if err = rows.Scan(&p.Path, &p.IsDir); err != nil {
			rows.Close()
			return err
		}
		candidates = append(candidates, p)
	}
	err = rows.Err()
	rows.Close()
	if err != nil || len(candidates) == 0 {
		return err
	}

	// Never wait for a mover while retaining a database transaction: it needs
	// SQLite to publish its new paths before releasing this same lock.
	if s.lockFavoriteWrites != nil {
		unlock := s.lockFavoriteWrites(spaceID, spaceID)
		defer unlock()
	}
	if err = s.FavoriteRootAvailable(ctx, spaceID, dir); err != nil {
		return err
	}
	stale := candidates[:0]
	for _, p := range candidates {
		if err := ctx.Err(); err != nil {
			return err
		}
		if favoriteDisappeared(dir, p) {
			stale = append(stale, p)
		}
	}
	if len(stale) == 0 {
		return nil
	}
	if err = s.FavoriteRootAvailable(ctx, spaceID, dir); err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, p := range stale {
		if _, err = tx.ExecContext(ctx, "DELETE FROM library_favorites WHERE space_id=? AND path=? AND is_dir=?", spaceID, p.Path, p.IsDir); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func favoriteDisappeared(root string, pin Favorite) bool {
	if !fs.ValidPath(pin.Path) {
		return false
	}
	for relative := pin.Path; relative != "."; relative = path.Dir(relative) {
		target, err := protocolfs.Resolve(root, relative)
		if err == nil {
			info, statErr := target.Stat()
			target.Dir.Close()
			if statErr == nil {
				if relative == pin.Path {
					return info.IsDir() != pin.IsDir
				}
				// A former parent directory was replaced by a regular file.
				return !info.IsDir()
			}
			err = statErr
		}
		if errors.Is(err, fs.ErrNotExist) {
			return true
		}
	}
	return false
}
