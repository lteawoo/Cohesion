package libraryindex

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"taeu.kr/cohesion/internal/platform/fsops"
)

type ContinueFile struct {
	RecentFile
	Kind     string  `json:"kind"`
	Position float64 `json:"position"`
	Total    float64 `json:"total"`
}

func (s *Service) ContinueFiles(ctx context.Context, userID int64, spaceIDs []int64) ([]ContinueFile, error) {
	files := make([]ContinueFile, 0, 3)
	if len(spaceIDs) == 0 {
		return files, nil
	}
	allowed, err := json.Marshal(spaceIDs)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT r.space_id,s.space_name,i.path,i.name,i.parent_path,i.size,i.mod_time,r.event_time,
 p.kind,p.position,p.total,p.version,s.space_path,l.root_id
 FROM library_recent_opened r
 JOIN library_progress p ON p.user_id=r.user_id AND p.space_id=r.space_id AND p.path=r.path
 JOIN file_search_index i ON i.space_id=r.space_id AND i.path=r.path AND i.is_dir=0
 JOIN space s ON s.id=r.space_id JOIN library_space_state l ON l.space_id=r.space_id AND l.offline=0
 WHERE r.user_id=? AND r.space_id IN (SELECT value FROM json_each(?)) AND p.position<p.total
 ORDER BY r.event_time DESC,r.space_id,r.path`, userID, string(allowed))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	online := make(map[int64]bool)
	for rows.Next() {
		var file ContinueFile
		var opened int64
		var version, root, rootID string
		if err := rows.Scan(&file.SpaceID, &file.SpaceName, &file.Path, &file.Name, &file.ParentPath, &file.Size, &file.ModTime,
			&opened, &file.Kind, &file.Position, &file.Total, &version, &root, &rootID); err != nil {
			return nil, err
		}
		ext := strings.ToLower(filepath.Ext(file.Name))
		if file.Kind == "video" && !IsVideo(file.Name) || file.Kind == "page" && ext != ".pdf" && ext != ".cbz" {
			continue
		}
		if _, checked := online[file.SpaceID]; !checked {
			online[file.SpaceID] = matchesContinueRoot(root, rootID)
		}
		if !online[file.SpaceID] {
			continue
		}
		source, err := InspectProgressSource(root, file.Path)
		if err != nil || source.version != version || source.Size() != file.Size || !source.ModTime().Equal(file.ModTime) {
			continue
		}
		file.EventTime = time.Unix(0, opened).UTC()
		files = append(files, file)
		if len(files) == 3 {
			break
		}
	}
	return files, rows.Err()
}

func matchesContinueRoot(path, expectedID string) bool {
	root, err := os.OpenRoot(path)
	if err != nil {
		return false
	}
	defer root.Close()
	id, err := fsops.DirectoryID(root)
	return err == nil && id == expectedID
}
