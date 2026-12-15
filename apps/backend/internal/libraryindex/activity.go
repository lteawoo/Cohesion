package libraryindex

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"
)

type ActivitySpace struct {
	times           timing
	SpaceID         int64  `json:"spaceId"`
	SpaceName       string `json:"spaceName"`
	Revision        int64  `json:"revision"`
	PreviewRevision int64  `json:"previewRevision"`
	Paused          bool   `json:"paused"`
	Unresolved      int    `json:"unresolved"`
	Connection      string `json:"connection,omitempty"`
	Offline         bool   `json:"offline"`
}

type ActivityItem struct {
	ETA            int                         `json:"eta,omitempty"`
	FailureReasons map[string]ThumbnailFailure `json:"failureReasons,omitempty"`
	FailurePaths   []string                    `json:"failurePaths"`
	ID             string                      `json:"id"`
	SpaceID        int64                       `json:"spaceId"`
	SpaceName      string                      `json:"spaceName"`
	Kind           string                      `json:"kind"`
	Status         string                      `json:"status"`
	Scope          string                      `json:"scope"`
	CurrentPath    string                      `json:"currentPath"`
	Discovered     int                         `json:"discovered"`
	Total          int                         `json:"total"`
	Completed      int                         `json:"completed"`
	Failed         int                         `json:"failed"`
	StartedAt      time.Time                   `json:"startedAt"`
	FinishedAt     *time.Time                  `json:"finishedAt,omitempty"`
}

type ActivityReport struct {
	AdminAlerts int             `json:"adminAlerts,omitempty"`
	Spaces      []ActivitySpace `json:"spaces"`
	Active      []ActivityItem  `json:"active"`
	Recent      []ActivityItem  `json:"recent"`
}

func (s *Service) Activity(ctx context.Context, ids []int64) (ActivityReport, error) {
	report := ActivityReport{Spaces: []ActivitySpace{}, Active: []ActivityItem{}, Recent: []ActivityItem{}}
	if len(ids) == 0 {
		return report, nil
	}
	allowed, err := json.Marshal(ids)
	if err != nil {
		return report, err
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return report, err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, `SELECT s.id,s.space_name,COALESCE(l.revision,0),COALESCE(p.revision,0),COALESCE(l.offline,0),COALESCE(c.paused,0),
 COUNT(*) FILTER(WHERE t.state='failed' OR t.retry_reason IS NOT NULL),`+workTiming+`
 FROM space s LEFT JOIN library_policy c ON c.space_id=s.id LEFT JOIN library_space_state l ON l.space_id=s.id LEFT JOIN library_preview_revision p ON p.space_id=s.id
 LEFT JOIN library_thumbnails t ON t.space_id=s.id AND t.state IN ('queued','running','failed')
 WHERE s.id IN (SELECT value FROM json_each(?)) GROUP BY s.id ORDER BY s.id`, string(allowed))
	if err != nil {
		return report, err
	}
	spaces := map[int64]ActivitySpace{}
	for rows.Next() {
		var v ActivitySpace
		if err = rows.Scan(&v.SpaceID, &v.SpaceName, &v.Revision, &v.PreviewRevision, &v.Offline, &v.Paused, &v.Unresolved, &v.times.queued, &v.times.running, &v.times.retry); err != nil {
			rows.Close()
			return report, err
		}
		spaces[v.SpaceID] = v
		report.Spaces = append(report.Spaces, v)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return report, err
	}
	recent, err := activityRows(ctx, tx, string(allowed), spaces, false)
	if err != nil {
		return report, err
	}
	report.Recent = recent
	active, err := activityRows(ctx, tx, string(allowed), spaces, true)
	if err != nil {
		return report, err
	}
	report.Active = active
	seen := make(map[string]bool, len(recent))
	for _, r := range recent {
		seen[r.ID] = true
	}
	s.mu.Lock()
	now := time.Now()
	diagnostics := make(map[int64]Diagnostics)
	for i := range report.Spaces {
		sp := &report.Spaces[i]
		d := s.diagnose(sp.SpaceID, sp.Paused || sp.Offline, sp.times, now)
		diagnostics[sp.SpaceID] = d
		if !sp.Paused && (sp.Offline || sp.Unresolved > 0 || d.Watch != "healthy" || d.ScanStalled || d.ThumbnailStalled) {
			report.AdminAlerts++
		}
		if !sp.Offline {
			continue
		}
		_, scanning := s.scanActivity[sp.SpaceID]
		switch {
		case sp.Paused:
			sp.Connection = "paused"
		case scanning || s.requested[sp.SpaceID] != 0:
			sp.Connection = "checking"
		case s.rootChanged[sp.SpaceID]:
			sp.Connection = "changed"
		default:
			sp.Connection = "offline"
		}
	}
	for i := range report.Active {
		v := &report.Active[i]
		if v.Kind == "thumbnail" && v.Status == "running" {
			v.ETA = diagnostics[v.SpaceID].estimate(v.Total - v.Completed - v.Failed)
		}
	}
	for id, v := range s.scanActivity {
		if sp, ok := spaces[id]; ok && !seen[v.ID] {
			v.SpaceName = sp.SpaceName
			report.Active = append(report.Active, v)
		}
	}
	s.mu.Unlock()
	sort.Slice(report.Active, func(i, j int) bool {
		a, b := report.Active[i], report.Active[j]
		if a.StartedAt.Equal(b.StartedAt) {
			if a.SpaceID != b.SpaceID {
				return a.SpaceID < b.SpaceID
			}
			return a.Scope < b.Scope
		}
		return a.StartedAt.Before(b.StartedAt)
	})
	return report, nil
}

func activityRows(ctx context.Context, tx *sql.Tx, allowed string, spaces map[int64]ActivitySpace, active bool) ([]ActivityItem, error) {
	filter := " AND a.finished >= (unixepoch()-3600)*1000 ORDER BY a.finished DESC,a.finished_order DESC LIMIT 20"
	current := "''"
	if active {
		filter = " AND a.finished IS NULL ORDER BY a.started,a.id"
		current = `COALESCE((SELECT path FROM library_thumbnails t WHERE t.space_id=a.space_id AND t.folder=a.scope AND t.state='running' LIMIT 1),'')`
	}
	rows, err := tx.QueryContext(ctx, `SELECT a.id,a.space_id,a.kind,a.scope,a.token,a.started,a.finished,a.total,a.completed,a.failed,a.discovered,`+current+`, (SELECT json_group_object(path,reason) FROM library_activity_failures f WHERE f.activity_id=a.id)
 FROM library_activity a WHERE a.space_id IN (SELECT value FROM json_each(?))`+filter, allowed)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []ActivityItem{}
	for rows.Next() {
		var v ActivityItem
		var id, started int64
		var finished sql.NullInt64
		var failures string
		if err = rows.Scan(&id, &v.SpaceID, &v.Kind, &v.Scope, &v.ID, &started, &finished, &v.Total, &v.Completed, &v.Failed, &v.Discovered, &v.CurrentPath, &failures); err != nil {
			return nil, err
		}
		if err = json.Unmarshal([]byte(failures), &v.FailureReasons); err != nil {
			return nil, err
		}
		v.FailurePaths = make([]string, 0, len(v.FailureReasons))
		for p, reason := range v.FailureReasons {
			if !visiblePath(p) {
				delete(v.FailureReasons, p)
				continue
			}
			v.FailurePaths = append(v.FailurePaths, p)
			v.FailureReasons[p] = reason.safe()
		}
		sort.Strings(v.FailurePaths)
		if v.ID == "" {
			v.ID = "thumbnail-" + strconv.FormatInt(id, 10)
		}
		sp := spaces[v.SpaceID]
		v.SpaceName = sp.SpaceName
		v.StartedAt = time.UnixMilli(started).UTC()
		if finished.Valid {
			at := time.UnixMilli(finished.Int64).UTC()
			v.FinishedAt = &at
			switch {
			case v.Failed == 0:
				v.Status = "completed"
			case v.Completed != 0:
				v.Status = "partial"
			default:
				v.Status = "failed"
			}
		} else {
			switch {
			case sp.Offline || sp.Paused && v.CurrentPath == "":
				v.Status = "paused"
			case v.CurrentPath != "":
				v.Status = "running"
			default:
				v.Status = "queued"
			}
		}
		result = append(result, v)
	}
	return result, rows.Err()
}

func scanScope(paths map[string]bool) string {
	common := ""
	first := true
	for p := range paths {
		if p == "." {
			return ""
		}
		if first {
			common = p
			first = false
			continue
		}
		for common != "" && p != common && !strings.HasPrefix(p, common+"/") {
			common = path.Dir(common)
			if common == "." {
				common = ""
			}
		}
	}
	return common
}

func (s *Service) startScan(id int64, paths map[string]bool) ActivityItem {
	now := time.Now().UTC()
	v := ActivityItem{FailurePaths: []string{}, ID: fmt.Sprintf("scan-%d-%d", id, now.UnixNano()), SpaceID: id, Kind: "scan", Status: "running", Scope: scanScope(paths), StartedAt: now}
	s.mu.Lock()
	if s.scanActivity == nil {
		s.scanActivity = map[int64]ActivityItem{}
	}
	s.metricsFor(id).scan = time.Now()
	s.scanActivity[id] = v
	s.progress[id] = 0
	s.mu.Unlock()
	return v
}

func (s *Service) endScan(id int64) {
	s.mu.Lock()
	delete(s.scanActivity, id)
	delete(s.progress, id)
	s.mu.Unlock()
}

func (s *Service) scanPosition(id int64, p string, discovered int) {
	s.mu.Lock()
	v := s.scanActivity[id]
	v.CurrentPath = p
	v.Discovered = discovered
	s.metricsFor(id).scan = time.Now()
	s.scanActivity[id] = v
	s.progress[id] = discovered
	s.mu.Unlock()
}

// Record changes in the catalog transaction. For an unavailable volume only
// its first failed scan is an activity; subsequent offline checks are silent.
func saveScan(ctx context.Context, db executor, v ActivityItem, completed, failed int) error {
	_, err := db.ExecContext(ctx, `INSERT INTO library_activity(space_id,kind,scope,token,started,finished,total,completed,failed,discovered)
 SELECT id,'scan',?,?,?,?,?,?,?,? FROM space WHERE id=?
 AND (?=0 OR NOT EXISTS(SELECT 1 FROM library_space_state WHERE space_id=space.id AND offline=1))`,
		v.Scope, v.ID, v.StartedAt.UnixMilli(), time.Now().UnixMilli(), completed+failed, completed, failed, v.Discovered, v.SpaceID, failed)
	return err
}
