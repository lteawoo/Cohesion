package space

import (
	"context"
	"database/sql"
	"strings"
	"time"

	sq "github.com/Masterminds/squirrel"
	spacepkg "taeu.kr/cohesion/internal/space"
)

type SearchIndexStore struct {
	db *sql.DB
	qb sq.StatementBuilderType
}

func NewSearchIndexStore(db *sql.DB) *SearchIndexStore {
	return &SearchIndexStore{
		db: db,
		qb: sq.StatementBuilder.PlaceholderFormat(sq.Question),
	}
}

func (s *SearchIndexStore) SearchEntries(ctx context.Context, spaceIDs []int64, o spacepkg.SearchOptions, limit int) ([]spacepkg.SearchIndexResult, error) {
	if len(spaceIDs) == 0 {
		return []spacepkg.SearchIndexResult{}, nil
	}

	rowsQuery := s.qb.
		Select(
			"idx.space_id",
			"sp.space_name",
			"idx.name",
			"idx.path",
			"idx.parent_path",
			"idx.is_dir",
			"idx.size",
			"idx.mod_time",
		).
		From("file_search_index idx").
		Join("space sp ON sp.id = idx.space_id").
		Join("file_search_index_state st ON st.space_id = idx.space_id").
		Where(sq.Eq{"idx.space_id": spaceIDs}).
		Where(sq.Eq{"st.dirty": 0}).
		Where("instr(idx.folded_name, ?) > 0", o.Query)
	if o.Folder != "" {
		rowsQuery = rowsQuery.Where("instr(idx.path, ?) = 1", o.Folder+"/")
	}
	if o.Kind != "" {
		rowsQuery = rowsQuery.Where(sq.Eq{"idx.is_dir": o.Kind == "folder"})
	}
	if exts := o.Extensions(); len(exts) > 0 {
		anySuffix := sq.Or{}
		for _, suffix := range exts {
			anySuffix = append(anySuffix, sq.Expr("idx.folded_name GLOB ?", "*"+suffix))
		}
		rowsQuery = rowsQuery.Where(anySuffix)
	}
	if o.Ext != "" {
		rowsQuery = rowsQuery.Where("idx.is_dir = 0 AND substr(idx.folded_name, -length(?)) = ?", "."+o.Ext, "."+o.Ext)
	}
	if o.MinSize != nil {
		rowsQuery = rowsQuery.Where("idx.size >= ?", *o.MinSize)
	}
	if o.MaxSize != nil {
		rowsQuery = rowsQuery.Where("idx.size <= ?", *o.MaxSize)
	}
	if o.From != nil {
		rowsQuery = rowsQuery.Where("unixepoch(idx.mod_time) >= ?", *o.From)
	}
	if o.Until != nil {
		rowsQuery = rowsQuery.Where("unixepoch(idx.mod_time) < ?", *o.Until)
	}

	switch strings.TrimPrefix(o.Sort, "-") {
	case "name":
		rowsQuery = rowsQuery.Column("idx.folded_name AS sort_key")
	case "size":
		rowsQuery = rowsQuery.Column("idx.size AS sort_key")
	case "modTime":
		rowsQuery = rowsQuery.Column("unixepoch(idx.mod_time) AS sort_key")
	default:
		rowsQuery = rowsQuery.Column("CASE WHEN idx.folded_name = ? THEN 0 WHEN instr(idx.folded_name, ?) = 1 THEN 1 ELSE 2 END AS sort_key", o.Query, o.Query)
	}
	page := s.qb.Select("space_id, space_name, name, path, parent_path, is_dir, size, mod_time").FromSelect(rowsQuery, "matches")
	direction, op := "ASC", ">"
	if strings.HasPrefix(o.Sort, "-") {
		direction, op = "DESC", "<"
	}
	if a := o.After; a != nil {
		var value any = a.Number
		if strings.TrimPrefix(o.Sort, "-") == "name" {
			value = a.Text
		}
		page = page.Where("(sort_key "+op+" ? OR (sort_key = ? AND (space_name, path, space_id) > (?, ?, ?)))", value, value, a.SpaceName, a.Path, a.SpaceID)
	}
	query, args, err := page.OrderBy("sort_key " + direction + ", space_name, path, space_id").Limit(uint64(limit)).ToSql()
	if err != nil {
		return nil, err
	}

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	results := []spacepkg.SearchIndexResult{}
	for rows.Next() {
		var item spacepkg.SearchIndexResult
		var isDir int
		if err := rows.Scan(
			&item.SpaceID,
			&item.SpaceName,
			&item.Name,
			&item.Path,
			&item.ParentPath,
			&isDir,
			&item.Size,
			&item.ModTime,
		); err != nil {
			return nil, err
		}
		item.IsDir = isDir == 1
		results = append(results, item)
	}
	return results, rows.Err()
}

func (s *SearchIndexStore) RecordIndexFailure(ctx context.Context, spaceID int64, failure string) error {
	if spaceID <= 0 || failure == "" {
		return nil
	}

	now := time.Now()
	_, err := s.db.ExecContext(
		ctx,
		`INSERT INTO file_search_index_state(space_id, dirty, last_error, updated_at)
		 VALUES (?, 1, ?, ?)
		 ON CONFLICT(space_id) DO UPDATE SET
		   dirty = 1,
		   last_error = excluded.last_error,
		   updated_at = excluded.updated_at`,
		spaceID,
		failure,
		now,
	)
	return err
}
