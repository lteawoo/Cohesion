package libraryindex

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"time"

	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
	"taeu.kr/cohesion/internal/platform/fsops"
	"taeu.kr/cohesion/internal/protocolfs"
)

// ProgressFile is the revision seen by the client. Preserve the timestamp's
// original spelling in query responses even if it uses a different UTC offset.
type ProgressFile struct {
	SpaceID int64  `json:"spaceId"`
	Path    string `json:"path"`
	Size    int64  `json:"size"`
	ModTime string `json:"modTime"`
}

func (f ProgressFile) Matches(info os.FileInfo) bool {
	modified, err := time.Parse(time.RFC3339Nano, f.ModTime)
	return err == nil && info.Mode().IsRegular() && info.Size() == f.Size && info.ModTime().Equal(modified)
}

type FileProgress struct {
	ProgressFile
	Kind       string  `json:"kind"`
	Position   float64 `json:"position"`
	Total      float64 `json:"total"`
	version    string
	storedPath string
}

func foldedProgressPath(path string) string {
	return cases.Fold().String(norm.NFC.String(path))
}

// ProgressSource binds a resume point to a readable regular file and its
// filesystem identity. On NTFS creation time alone can be inherited by a
// replacement file, even with matching byte count and modification time.
type ProgressSource struct {
	os.FileInfo
	version string
}

func (s ProgressSource) Revision() string { return previewToken(s.version) }

func InspectProgressSource(root, path string) (ProgressSource, error) {
	var source ProgressSource
	target, err := protocolfs.Resolve(root, path)
	if err != nil {
		return source, err
	}
	defer target.Dir.Close()
	f, err := target.Open(os.O_RDONLY, 0)
	if err != nil {
		return source, err
	}
	defer f.Close()
	source.FileInfo, err = f.Stat()
	if err != nil {
		return source, err
	}
	return OpenFileProgressSource(f, source.FileInfo)
}

// OpenFileProgressSource uses the same identity for a preview and a progress query.
func OpenFileProgressSource(f *os.File, info os.FileInfo) (ProgressSource, error) {
	source := ProgressSource{FileInfo: info}
	if !source.Mode().IsRegular() {
		return source, os.ErrPermission
	}
	id, err := fsops.FileID(f)
	if err != nil {
		return source, err
	}
	source.version = fmt.Sprintf("%s:%x:%x", id, source.Size(), source.ModTime().UnixNano())
	return source, nil
}

func (p FileProgress) MatchesSource(root string, source ProgressSource) bool {
	if !p.Matches(source.FileInfo) || source.version != p.version {
		return false
	}
	// A case-sensitive volume can contain two distinct spellings, even hard
	// links to the same inode. Confirm aliases with the directory entry.
	return p.Path == p.storedPath || protocolfs.FavoritePath(root, p.Path) == p.storedPath
}

func (s *Service) SaveProgress(ctx context.Context, userID int64, p FileProgress, source ProgressSource) error {
	if p.Position == 0 || p.Kind == "page" && p.Position == 1 || p.Kind == "video" && p.Position == p.Total {
		_, err := s.db.ExecContext(ctx, "DELETE FROM library_progress WHERE user_id=? AND space_id=? AND path=?", userID, p.SpaceID, p.Path)
		return err
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO library_progress(user_id,space_id,path,folded_path,version,kind,position,total) VALUES(?,?,?,?,?,?,?,?)
ON CONFLICT(user_id,space_id,path) DO UPDATE SET version=excluded.version,kind=excluded.kind,position=excluded.position,total=excluded.total`,
		userID, p.SpaceID, p.Path, foldedProgressPath(p.Path), source.version, p.Kind, p.Position, p.Total)
	return err
}

// Query only the requested keys. The handler checks the current source before
// returning a saved position, so files with no record need no filesystem I/O.
func (s *Service) ProgressFor(ctx context.Context, userID int64, files []ProgressFile) ([]FileProgress, error) {
	type lookup struct {
		SpaceID int64  `json:"spaceId"`
		Path    string `json:"path"`
	}
	keys := make([]lookup, len(files))
	for i, file := range files {
		keys[i] = lookup{SpaceID: file.SpaceID, Path: foldedProgressPath(file.Path)}
	}
	params, err := json.Marshal(keys)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT r.key,p.path,p.version,p.kind,p.position,p.total
FROM json_each(?) r CROSS JOIN library_progress p
WHERE p.user_id=? AND p.space_id=json_extract(r.value,'$.spaceId') AND p.folded_path=json_extract(r.value,'$.path')`, string(params), userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []FileProgress
	for rows.Next() {
		var i int
		var p FileProgress
		if err := rows.Scan(&i, &p.storedPath, &p.version, &p.Kind, &p.Position, &p.Total); err != nil {
			return nil, err
		}
		p.ProgressFile = files[i]
		result = append(result, p)
	}
	return result, rows.Err()
}
