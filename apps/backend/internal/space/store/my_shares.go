package space

import (
	"context"
	"database/sql"
	"path"
	"path/filepath"
)

type ShareKind string

const (
	ShareDownload       ShareKind = "download"
	ShareRequest        ShareKind = "request"
	ShareRevoked                  = "revoked"
	ShareExpired                  = "expired"
	shareHistorySeconds           = 90 * 24 * 60 * 60
)

type Share struct {
	ID           int64     `json:"id"`
	Kind         ShareKind `json:"kind"`
	Name         string    `json:"name"`
	SpaceID      int64     `json:"spaceId"`
	SpaceName    string    `json:"spaceName"`
	ItemCount    int64     `json:"itemCount"`
	ByteCount    int64     `json:"byteCount"`
	Expires      int64     `json:"expires,omitempty"`
	Token        string    `json:"token,omitempty"`
	PublicOrigin string    `json:"publicOrigin,omitempty"`
	Path         string    `json:"path,omitempty"`
	ByteLimit    int64     `json:"byteLimit,omitempty"`
	ClosedAt     int64     `json:"closedAt,omitempty"`
	Reason       string    `json:"reason,omitempty"`
}

func (s *TransferStore) ActiveShares(ctx context.Context, owner int64) ([]Share, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT d.id AS id,'download' AS kind,CASE WHEN d.manifest='' THEN '' ELSE COALESCE(json_extract(d.manifest,'$[0].name'),'') END,d.space_id,s.space_name,
       CASE WHEN d.manifest='' THEN 1 ELSE json_array_length(d.manifest) END,
       d.size,d.expires,d.token,d.path,0,d.created_at AS created_at
  FROM download_links d JOIN space s ON s.id=d.space_id
 WHERE d.owner=? AND d.expires>unixepoch()
UNION ALL
SELECT r.id,'request',r.title,r.space_id,s.space_name,r.received_files,r.received,
       r.expires,r.token,r.folder,r.byte_limit,r.created_at
  FROM file_requests r JOIN space s ON s.id=r.space_id
 WHERE r.owner=? AND r.closed=0 AND r.expires>unixepoch()
ORDER BY created_at DESC, id DESC, kind`, owner, owner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []Share{}
	for rows.Next() {
		var item Share
		var createdAt int64
		if err := rows.Scan(&item.ID, &item.Kind, &item.Name, &item.SpaceID, &item.SpaceName, &item.ItemCount, &item.ByteCount,
			&item.Expires, &item.Token, &item.Path, &item.ByteLimit, &createdAt); err != nil {
			return nil, err
		}
		switch item.Kind {
		case ShareDownload:
			item.Name = shareDownloadName(item.Path, item.Name)
		case ShareRequest:
			item.Path = filepath.ToSlash(item.Path)
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *TransferStore) ShareHistory(ctx context.Context, owner int64) ([]Share, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT h.share_id,h.kind,h.name,h.space_id,h.space_name,h.item_count,h.byte_count,h.closed_at,h.reason
 FROM share_history h JOIN space s ON s.id=h.space_id
 WHERE h.owner=? AND h.closed_at>unixepoch()-? ORDER BY h.closed_at DESC,h.kind,h.share_id DESC`, owner, shareHistorySeconds)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []Share{}
	for rows.Next() {
		var item Share
		if err := rows.Scan(&item.ID, &item.Kind, &item.Name, &item.SpaceID, &item.SpaceName, &item.ItemCount, &item.ByteCount, &item.ClosedAt, &item.Reason); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

// ActiveShareSpace looks up the owned share's space before checking its capability.
func (s *TransferStore) ActiveShareSpace(ctx context.Context, kind ShareKind, id, owner int64) (int64, error) {
	query := `SELECT d.space_id FROM download_links d JOIN space s ON s.id=d.space_id WHERE d.id=? AND d.owner=? AND d.expires>unixepoch()`
	if kind == ShareRequest {
		query = `SELECT r.space_id FROM file_requests r JOIN space s ON s.id=r.space_id WHERE r.id=? AND r.owner=? AND r.closed=0 AND r.expires>unixepoch()`
	}
	var spaceID int64
	err := s.db.QueryRowContext(ctx, query, id, owner).Scan(&spaceID)
	return spaceID, err
}

func (s *TransferStore) SetShareExpiry(ctx context.Context, kind ShareKind, id, owner, spaceID, expires int64) error {
	query := `UPDATE download_links SET expires=? WHERE id=? AND owner=? AND space_id=? AND expires>unixepoch() AND ?>unixepoch() RETURNING id`
	if kind == ShareRequest {
		query = `UPDATE file_requests SET expires=? WHERE id=? AND owner=? AND space_id=? AND closed=0 AND expires>unixepoch() AND ?>unixepoch() RETURNING id`
	}
	return s.db.QueryRowContext(ctx, query, expires, id, owner, spaceID, expires).Scan(&id)
}

func (s *TransferStore) ShareHistorySpace(ctx context.Context, kind ShareKind, id, owner int64) (int64, error) {
	var spaceID int64
	err := s.db.QueryRowContext(ctx, `SELECT h.space_id FROM share_history h JOIN space s ON s.id=h.space_id
 WHERE h.kind=? AND h.share_id=? AND h.owner=? AND h.closed_at>unixepoch()-?`, kind, id, owner, shareHistorySeconds).Scan(&spaceID)
	return spaceID, err
}

func (s *TransferStore) DeleteShareHistory(ctx context.Context, kind ShareKind, id, owner, spaceID int64) error {
	return s.db.QueryRowContext(ctx, `DELETE FROM share_history WHERE kind=? AND share_id=? AND owner=? AND space_id=?
 AND closed_at>unixepoch()-? RETURNING share_id`, kind, id, owner, spaceID, shareHistorySeconds).Scan(&id)
}

func (s *TransferStore) PurgeShareHistory(ctx context.Context, now int64) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM share_history WHERE closed_at<=?
 OR NOT EXISTS(SELECT 1 FROM users WHERE id=share_history.owner)
 OR NOT EXISTS(SELECT 1 FROM space WHERE id=share_history.space_id)`, now-shareHistorySeconds)
	return err
}

func archiveDownload(ctx context.Context, tx *sql.Tx, link DownloadLink, closedAt int64, reason string) error {
	count := len(link.Items)
	var firstName string
	if count == 0 {
		count = 1
	} else {
		firstName = link.Items[0].Name
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO share_history(kind,share_id,owner,space_id,space_name,name,item_count,byte_count,closed_at,reason)
 SELECT 'download',?,?,s.id,s.space_name,?,?,?,?,? FROM space s WHERE s.id=? AND EXISTS(SELECT 1 FROM users WHERE id=?)`,
		link.ID, link.Owner, shareDownloadName(link.Path, firstName), count, link.Size, closedAt, reason, link.SpaceID, link.Owner)
	return err
}

func shareDownloadName(filePath, firstName string) string {
	if filePath != "" {
		return path.Base(filePath)
	}
	if firstName != "" {
		return firstName
	}
	return BundleDownloadName
}
