package libraryindex

import (
	"context"
	"encoding/base64"
	"time"
)

type ProcessingSpace struct {
	Diagnostics Diagnostics `json:"diagnostics"`
	SpaceID     int64       `json:"spaceId"`
	SpaceName   string      `json:"spaceName"`
	Pending     int         `json:"pending"`
	Running     int         `json:"running"`
	Failed      int         `json:"failed"`
	Retryable   int         `json:"retryable"`
	Scanning    bool        `json:"scanning"`
	Paused      bool        `json:"paused"`
	Offline     bool        `json:"offline"`
}

const processingCounts = `SELECT s.id,s.space_name,s.space_path,COALESCE(l.offline,0),
 COUNT(*) FILTER(WHERE t.state='queued'),COUNT(*) FILTER(WHERE t.state='running'),
 COUNT(*) FILTER(WHERE t.state='failed' OR t.retry_reason IS NOT NULL),COUNT(*) FILTER(WHERE t.state='failed'),COALESCE(c.paused,0),` + workTiming + `, COALESCE((SELECT unixepoch(last_indexed_at)*1000 FROM file_search_index_state WHERE space_id=s.id),0)
 FROM space s LEFT JOIN library_policy c ON c.space_id=s.id LEFT JOIN library_space_state l ON l.space_id=s.id
 LEFT JOIN library_thumbnails t ON t.space_id=s.id AND t.state IN ('queued','running','failed')
 GROUP BY s.id ORDER BY s.id`

// ProcessingSpaces reads live work, including an unresolved failure during its
// retry. The partial covering index omits ready entries and their cached JPEGs.
func (s *Service) ProcessingSpaces(ctx context.Context, protected func(string) (bool, error)) ([]ProcessingSpace, error) {
	rows, err := s.db.QueryContext(ctx, processingCounts)
	if err != nil {
		return nil, err
	}
	type candidate struct {
		ProcessingSpace
		root    string
		times   timing
		indexed int64
	}
	var candidates []candidate
	for rows.Next() {
		var v candidate
		if err = rows.Scan(&v.SpaceID, &v.SpaceName, &v.root, &v.Offline, &v.Pending, &v.Running, &v.Failed, &v.Retryable, &v.Paused, &v.times.queued, &v.times.running, &v.times.retry, &v.indexed); err != nil {
			rows.Close()
			return nil, err
		}
		candidates = append(candidates, v)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	result := make([]ProcessingSpace, 0, len(candidates))
	for _, v := range candidates {
		// Storage overlap checks may access a disconnected mount. Release SQLite first.
		if blocked, err := protected(v.root); err != nil || blocked {
			continue
		}
		s.mu.Lock()
		_, v.Scanning = s.progress[v.SpaceID]
		v.Diagnostics = s.diagnose(v.SpaceID, v.Offline || v.Paused, v.times, time.Now())
		v.Diagnostics.LastIndexed = v.indexed
		v.Diagnostics.ETA = v.Diagnostics.estimate(v.Pending + v.Running)
		s.mu.Unlock()
		result = append(result, v.ProcessingSpace)
	}
	return result, nil
}

type ProcessingFailure struct {
	Path   string           `json:"path"`
	Reason ThumbnailFailure `json:"reason"`
	State  string           `json:"state"`
}

type FailurePage struct {
	Items      []ProcessingFailure `json:"items"`
	NextCursor string              `json:"nextCursor"`
}

const MaxFailurePage = 100

func ParseFailureCursor(cursor string) (string, bool) {
	if cursor == "" {
		return "", true
	}
	data, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil || !visiblePath(string(data)) {
		return "", false
	}
	return string(data), true
}

func (s *Service) ProcessingFailures(ctx context.Context, id int64, after string, limit int) (FailurePage, error) {
	page := FailurePage{Items: []ProcessingFailure{}}
	limit = max(1, min(limit, MaxFailurePage))
	rows, err := s.db.QueryContext(ctx, `SELECT path,state,CASE WHEN state='failed' THEN failure_reason ELSE retry_reason END
 FROM library_thumbnails WHERE space_id=? AND path>? AND (state='failed' OR retry_reason IS NOT NULL) ORDER BY path`, id, after)
	if err != nil {
		return page, err
	}
	defer rows.Close()
	for rows.Next() {
		var v ProcessingFailure
		if err = rows.Scan(&v.Path, &v.State, &v.Reason); err != nil {
			return page, err
		}
		if !visiblePath(v.Path) {
			continue
		}
		if len(page.Items) == limit {
			page.NextCursor = base64.RawURLEncoding.EncodeToString([]byte(page.Items[limit-1].Path))
			break
		}
		v.Reason = v.Reason.safe()
		page.Items = append(page.Items, v)
	}
	return page, rows.Err()
}
