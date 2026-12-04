package libraryindex

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

type RecentFile struct {
	SpaceID    int64     `json:"spaceId"`
	SpaceName  string    `json:"spaceName"`
	Path       string    `json:"path"`
	Name       string    `json:"name"`
	ParentPath string    `json:"parentPath"`
	IsDir      bool      `json:"isDir"`
	Size       int64     `json:"size"`
	ModTime    time.Time `json:"modTime"`
	EventTime  time.Time `json:"eventTime"`
}

func (s *Service) Recent(ctx context.Context, kind string, userID int64, spaceIDs []int64, limit int) ([]RecentFile, error) {
	items := []RecentFile{}
	if len(spaceIDs) == 0 || limit <= 0 {
		return items, nil
	}
	allowed, err := json.Marshal(spaceIDs)
	if err != nil {
		return nil, err
	}
	table := "library_recent_added"
	filter := ""
	args := []any{string(allowed)}
	switch kind {
	case "added":
	case "opened":
		table = "library_recent_opened"
		filter = " AND r.user_id=?"
		args = append(args, userID)
	default:
		return nil, errors.New("unknown recent file list")
	}
	args = append(args, limit)
	rows, err := s.db.QueryContext(ctx, `SELECT i.space_id,s.space_name,i.path,i.name,i.parent_path,i.size,i.mod_time,r.event_time
 FROM `+table+` r JOIN file_search_index i ON i.space_id=r.space_id AND i.path=r.path AND i.is_dir=0
 JOIN space s ON s.id=i.space_id JOIN library_space_state l ON l.space_id=i.space_id AND l.offline=0
 WHERE r.space_id IN (SELECT value FROM json_each(?))`+filter+`
 ORDER BY r.event_time DESC,r.space_id,r.path LIMIT ?`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var item RecentFile
		var nanos int64
		if err = rows.Scan(&item.SpaceID, &item.SpaceName, &item.Path, &item.Name, &item.ParentPath, &item.Size, &item.ModTime, &nanos); err != nil {
			return nil, err
		}
		item.EventTime = time.Unix(0, nanos).UTC()
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *Service) RecordOpened(ctx context.Context, userID, spaceID int64, path string) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO library_recent_opened(user_id,space_id,path,event_time) VALUES(?,?,?,?)
 ON CONFLICT(user_id,space_id,path) DO UPDATE SET event_time=MAX(event_time,excluded.event_time)`, userID, spaceID, path, time.Now().UnixNano())
	return err
}

func forgetRecentFile(ctx context.Context, tx *sql.Tx, spaceID int64, path string) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM library_recent_added WHERE space_id=? AND path=?", spaceID, path); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, "DELETE FROM library_recent_opened WHERE space_id=? AND path=?", spaceID, path)
	return err
}
