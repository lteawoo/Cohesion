package libraryindex

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

type Counts struct {
	Pending   int `json:"pending"`
	Running   int `json:"running"`
	Completed int `json:"completed"`
	Failed    int `json:"failed"`
}
type Folder struct {
	Path string `json:"path"`
	Counts
}
type Failure struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}
type Status struct {
	Counts
	Scanning   bool      `json:"scanning"`
	Offline    bool      `json:"offline"`
	Discovered int       `json:"discovered"`
	Revision   int64     `json:"revision"`
	UpdatedAt  string    `json:"updatedAt"`
	Folders    []Folder  `json:"folders"`
	Failures   []Failure `json:"failures"`
}

const totals = `COUNT(*) FILTER(WHERE state='queued'),COUNT(*) FILTER(WHERE state='running'),
 COUNT(*) FILTER(WHERE state='ready'),COUNT(*) FILTER(WHERE state='failed')`

func (s *Service) Status(ctx context.Context, id int64) (Status, error) {
	v := Status{Folders: []Folder{}, Failures: []Failure{}}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return v, err
	}
	defer tx.Rollback()
	err = tx.QueryRowContext(ctx, `SELECT offline,revision FROM library_space_state WHERE space_id=?`, id).Scan(&v.Offline, &v.Revision)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return v, err
	}
	s.mu.Lock()
	v.Discovered, v.Scanning = s.progress[id]
	s.mu.Unlock()
	if !v.Scanning {
		if err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM file_search_index WHERE space_id=?`, id).Scan(&v.Discovered); err != nil {
			return v, err
		}
	}
	var updated int64
	if err = tx.QueryRowContext(ctx, `SELECT `+totals+`,COALESCE(MAX(updated),0) FROM library_thumbnails WHERE space_id=?`, id).Scan(&v.Pending, &v.Running, &v.Completed, &v.Failed, &updated); err != nil {
		return v, err
	}
	if updated > 0 {
		v.UpdatedAt = time.UnixMilli(updated).UTC().Format(time.RFC3339Nano)
	}
	rows, err := tx.QueryContext(ctx, `SELECT folder,`+totals+` FROM library_thumbnails WHERE space_id=? GROUP BY folder
 ORDER BY COUNT(*) FILTER(WHERE state IN ('running','queued','failed')) DESC,MAX(updated) DESC,folder LIMIT 20`, id)
	if err != nil {
		return v, err
	}
	for rows.Next() {
		var f Folder
		if err = rows.Scan(&f.Path, &f.Pending, &f.Running, &f.Completed, &f.Failed); err != nil {
			break
		}
		v.Folders = append(v.Folders, f)
	}
	if err == nil {
		err = rows.Err()
	}
	rows.Close()
	if err != nil {
		return v, err
	}
	rows, err = tx.QueryContext(ctx, `SELECT path FROM library_thumbnails WHERE space_id=? AND state='failed' ORDER BY updated DESC,path LIMIT 20`, id)
	if err != nil {
		return v, err
	}
	defer rows.Close()
	for rows.Next() {
		f := Failure{Reason: "thumbnailUnavailable"}
		if err = rows.Scan(&f.Path); err != nil {
			return v, err
		}
		v.Failures = append(v.Failures, f)
	}
	return v, rows.Err()
}
