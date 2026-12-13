package libraryindex

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path"
	"runtime"
	"slices"
	"strings"
	"time"
)

const MaxWorkers = 4

var ErrInvalidPolicy = errors.New("invalid indexing settings")
var ErrStalePolicy = errors.New("indexing settings changed")

type Policy struct {
	Version    int64    `json:"version"`
	Enabled    bool     `json:"enabled"`
	Thumbnails bool     `json:"thumbnails"`
	Paused     bool     `json:"paused"`
	Priority   int      `json:"priority"`
	Folders    []string `json:"folders"`
	Extensions []string `json:"extensions"`
}

func (p *Policy) validate() error {
	if p.Priority < -1 || p.Priority > 1 || len(p.Folders) > 100 || len(p.Extensions) > 100 || p.Folders == nil || p.Extensions == nil {
		return ErrInvalidPolicy
	}
	for _, dir := range p.Folders {
		if len(dir) > 1024 || dir == "." || !visiblePath(dir) || strings.ContainsAny(dir, "\\:\x00\r\n") || path.Clean(dir) != dir || strings.TrimSpace(dir) != dir {
			return ErrInvalidPolicy
		}
	}
	for i, ext := range p.Extensions {
		if len(ext) < 2 || len(ext) > 64 || ext[0] != '.' || strings.ContainsAny(ext[1:], ". /\\:\x00\n\t\r*?") {
			return ErrInvalidPolicy
		}
		p.Extensions[i] = strings.ToLower(ext)
	}
	return nil
}

func (p Policy) excludes(name string, dir bool) bool {
	if !p.Enabled {
		return true
	}
	for _, folder := range p.Folders {
		if runtime.GOOS == "windows" {
			folder = strings.ToLower(folder)
			name = strings.ToLower(name)
		}
		if name == folder || strings.HasPrefix(name, folder+"/") {
			return true
		}
	}
	if !dir && len(p.Extensions) > 0 {
		ext := strings.ToLower(path.Ext(name))
		for _, excluded := range p.Extensions {
			if ext == excluded {
				return true
			}
		}
	}
	return false
}

func (s *Service) policy(ctx context.Context, id int64) (Policy, error) {
	p := Policy{Enabled: true, Thumbnails: true, Folders: []string{}, Extensions: []string{}}
	var raw string
	err := s.db.QueryRowContext(ctx, "SELECT settings FROM library_policy WHERE space_id=?", id).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return p, nil
	}
	if err == nil {
		err = json.Unmarshal([]byte(raw), &p)
	}
	return p, err
}

func (s *Service) SavePolicy(ctx context.Context, id int64, p Policy) error {
	if err := p.validate(); err != nil {
		return err
	}
	previous, err := s.policy(ctx, id)
	if err != nil {
		return err
	}
	if p.Version != previous.Version {
		return ErrStalePolicy
	}
	p.Version++
	raw, err := json.Marshal(p)
	if err != nil {
		return err
	}
	res, err := s.db.ExecContext(ctx, `INSERT INTO library_policy(space_id,version,settings,paused,priority) VALUES(?,?,?,?,?)
 ON CONFLICT(space_id) DO UPDATE SET version=excluded.version,settings=excluded.settings,paused=excluded.paused,priority=excluded.priority WHERE library_policy.version=excluded.version-1`, id, p.Version, string(raw), p.Paused, p.Priority)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return ErrStalePolicy
	}
	s.wakeWorkers()
	if !p.Paused && (previous.Paused || p.Enabled != previous.Enabled || p.Thumbnails != previous.Thumbnails || !slices.Equal(p.Folders, previous.Folders) || !slices.Equal(p.Extensions, previous.Extensions)) {
		s.Notify(id)
	}
	return nil
}

func (s *Service) SetWorkers(ctx context.Context, n int) error {
	if n < 1 || n > MaxWorkers {
		return ErrInvalidPolicy
	}
	_, err := s.db.ExecContext(ctx, "UPDATE library_workers SET slots=? WHERE id=1", n)
	if err == nil {
		s.wakeWorkers()
	}
	return err
}

type IndexDetail struct {
	Policy   Policy        `json:"policy"`
	Files    int           `json:"files"`
	Folders  int           `json:"folders"`
	Ready    int           `json:"ready"`
	Checked  int64         `json:"checked"`
	History  []scanSummary `json:"history"`
	Checking bool          `json:"checking"`
}

func (s *Service) IndexDetail(ctx context.Context, id int64) (IndexDetail, error) {
	d := IndexDetail{History: []scanSummary{}}
	p, err := s.policy(ctx, id)
	if err != nil {
		return d, err
	}
	d.Policy = p
	err = s.db.QueryRowContext(ctx, `SELECT count(*) FILTER(WHERE is_dir=0),count(*) FILTER(WHERE is_dir=1),
 (SELECT count(*) FROM library_thumbnails WHERE space_id=? AND state='ready' AND jpeg IS NOT NULL),
 COALESCE((SELECT unixepoch(last_indexed_at)*1000 FROM file_search_index_state WHERE space_id=?),0)
 FROM file_search_index WHERE space_id=?`, id, id, id).Scan(&d.Files, &d.Folders, &d.Ready, &d.Checked)
	if err != nil {
		return d, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT summary FROM library_scan_history WHERE space_id=? AND finished>=? ORDER BY id DESC LIMIT 50`, id, historyCutoff())
	if err != nil {
		return d, err
	}
	defer rows.Close()
	for rows.Next() {
		var summary scanSummary
		var raw string
		if err = rows.Scan(&raw); err != nil {
			return d, err
		}
		if err = json.Unmarshal([]byte(raw), &summary); err != nil {
			return d, err
		}
		d.History = append(d.History, summary)
	}
	s.mu.Lock()
	_, active := s.scanActivity[id]
	d.Checking = active || s.requested[id] != 0
	s.mu.Unlock()
	return d, rows.Err()
}

type scanSummary struct {
	Finished   int64        `json:"finished"`
	Scope      string       `json:"scope"`
	Full       bool         `json:"full"`
	Discovered int          `json:"discovered"`
	Added      int          `json:"added"`
	Modified   int          `json:"modified"`
	Removed    int          `json:"removed"`
	Excluded   int          `json:"excluded"`
	Changes    []scanChange `json:"changes"`
}
type scanChange struct {
	Kind string `json:"kind"`
	Path string `json:"path"`
}

func (v *scanSummary) change(kind, name string) {
	switch kind {
	case "added":
		v.Added++
	case "modified":
		v.Modified++
	case "removed":
		v.Removed++
	case "excluded":
		v.Excluded++
	}
	if len(v.Changes) < 100 && len(name) <= 1024 {
		v.Changes = append(v.Changes, scanChange{kind, name})
	}
}
func historyCutoff() int64 { return time.Now().Add(-30 * 24 * time.Hour).UnixMilli() }
func (v scanSummary) save(ctx context.Context, tx *sql.Tx, id int64) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO library_scan_history(space_id,finished,summary) VALUES(?,?,?)", id, v.Finished, string(data)); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `DELETE FROM library_scan_history WHERE space_id=? AND id IN (SELECT id FROM library_scan_history WHERE space_id=? ORDER BY id DESC LIMIT -1 OFFSET 50)`, id, id)
	return err
}

func (s *Service) Workers(ctx context.Context) (int, error) {
	var slots int
	err := s.db.QueryRowContext(ctx, "SELECT slots FROM library_workers WHERE id=1").Scan(&slots)
	return slots, err
}

func (s *Service) Paused(ctx context.Context, id int64) (bool, error) {
	p, err := s.policy(ctx, id)
	return p.Paused, err
}
