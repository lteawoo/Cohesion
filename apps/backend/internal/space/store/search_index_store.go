package space

import (
	"context"
	"database/sql"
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

func (s *SearchIndexStore) SearchEntries(ctx context.Context, spaceIDs []int64, queryLower string, limit int) ([]spacepkg.SearchIndexResult, error) {
	if len(spaceIDs) == 0 {
		return []spacepkg.SearchIndexResult{}, nil
	}

	query, args, err := s.qb.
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
		Where("instr(idx.folded_name, ?) > 0", queryLower).
		OrderByClause("CASE WHEN idx.folded_name = ? THEN 0 WHEN instr(idx.folded_name, ?) = 1 THEN 1 ELSE 2 END, sp.space_name, idx.path, idx.name", queryLower, queryLower).
		Limit(uint64(limit)).
		ToSql()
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
