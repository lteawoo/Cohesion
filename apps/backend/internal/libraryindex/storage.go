package libraryindex

import (
	"context"
	"strings"
	"time"
)

type StorageFile struct {
	SpaceID   int64     `json:"spaceId"`
	Path      string    `json:"path"`
	Size      int64     `json:"size"`
	Modified  time.Time `json:"modified"`
	Protected bool      `json:"protected,omitempty"`
}

type StorageHistory struct {
	Day   string `json:"day"`
	Bytes int64  `json:"bytes"`
}

func (s *Service) StorageFiles(ctx context.Context, id, user int64) ([]StorageFile, []StorageHistory, error) {
	policy, err := s.policy(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	history := []StorageHistory{}
	rows, err := s.db.QueryContext(ctx, "SELECT day,bytes FROM storage_daily WHERE space_id=? ORDER BY day DESC LIMIT 90", id)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var v StorageHistory
		if err := rows.Scan(&v.Day, &v.Bytes); err != nil {
			return nil, nil, err
		}
		history = append(history, v)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	rows, err = s.db.QueryContext(ctx, `SELECT path,size,mod_time,
 EXISTS(SELECT 1 FROM library_favorites WHERE space_id=f.space_id AND path=f.path AND user_id=?)
 OR EXISTS(SELECT 1 FROM download_links WHERE space_id=f.space_id AND path=f.path AND expires>?)
 FROM file_search_index f WHERE space_id=? AND is_dir=0 ORDER BY path`, user, time.Now().Unix(), id)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	var files []StorageFile
	for rows.Next() {
		f := StorageFile{SpaceID: id}
		if err := rows.Scan(&f.Path, &f.Size, &f.Modified, &f.Protected); err != nil {
			return nil, nil, err
		}
		if !policy.excludes(f.Path, false) && !strings.Contains("/"+f.Path, "/.") {
			files = append(files, f)
		}
	}
	return files, history, rows.Err()
}

func (s *Service) StorageCurrent(ctx context.Context, f StorageFile) bool {
	p, err := s.policy(ctx, f.SpaceID)
	if err != nil || p.excludes(f.Path, false) {
		return false
	}
	var modified time.Time
	err = s.db.QueryRowContext(ctx, `SELECT mod_time FROM file_search_index WHERE space_id=? AND path=? AND is_dir=0 AND size=?`, f.SpaceID, f.Path, f.Size).Scan(&modified)
	return err == nil && modified.Equal(f.Modified)
}
