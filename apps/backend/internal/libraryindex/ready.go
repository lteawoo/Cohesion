package libraryindex

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"
)

// ReadyPreviews only reads source versions, without loading image blobs or touching the queue.
func (s *Service) ReadyPreviews(ctx context.Context, spaceID int64, paths []string) (map[string]string, error) {
	ready := make(map[string]string)
	args := []any{spaceID}
	for _, name := range paths {
		if visiblePath(name) {
			args = append(args, name)
		}
	}
	if len(args) == 1 {
		return ready, nil
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(args)-1), ",")
	rows, err := s.db.QueryContext(ctx, "SELECT path,version,poster_revision FROM library_thumbnails WHERE space_id=? AND (state='ready' OR jpeg IS NOT NULL) AND path IN ("+placeholders+")", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var name, version string
		var revision int
		if err := rows.Scan(&name, &version, &revision); err != nil {
			return nil, err
		}
		ready[name] = posterToken(version, revision)
	}
	return ready, rows.Err()
}

func posterToken(source string, revision int) string {
	if revision == 0 {
		return previewToken(source)
	}
	return previewToken(source + "\x00poster:" + strconv.Itoa(revision))
}

// The public cache token keeps filesystem device and inode identities private.
func previewToken(version string) string {
	digest := sha256.Sum256([]byte(version))
	return hex.EncodeToString(digest[:16])
}
