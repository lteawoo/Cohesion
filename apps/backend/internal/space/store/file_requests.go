package space

import (
	"context"
	"encoding/json"
	"errors"
	"time"
)

type FileRequest struct {
	UnverifiedFolder bool   `json:"unverifiedFolder,omitempty"`
	PublicOrigin     string `json:"publicOrigin,omitempty"`
	ID               int64  `json:"id"`
	Owner            int64  `json:"-"`
	SpaceID          int64  `json:"-"`
	Root             string `json:"-"`
	Folder           string `json:"folder"`
	FolderID         string `json:"-"`
	Token            string `json:"token"`
	Title            string `json:"title"`
	Expires          int64  `json:"expires"`
	ByteLimit        int64  `json:"byteLimit"`
	Received         int64  `json:"received"`
	Closed           bool   `json:"closed"`
}

const requestColumns = "id,owner,space_id,root,folder,folder_id,token,title,expires,byte_limit,received,closed"

func scanFileRequest(row interface{ Scan(...any) error }) (*FileRequest, error) {
	var f FileRequest
	err := row.Scan(&f.ID, &f.Owner, &f.SpaceID, &f.Root, &f.Folder, &f.FolderID, &f.Token, &f.Title, &f.Expires, &f.ByteLimit, &f.Received, &f.Closed)
	return &f, err
}

func (s *TransferStore) CreateFileRequest(ctx context.Context, f *FileRequest) error {
	res, err := s.db.ExecContext(ctx, `INSERT INTO file_requests(owner,space_id,root,folder,folder_id,token,title,expires,byte_limit,created_at)
 VALUES(?,?,?,?,?,?,?,?,?,?)`, f.Owner, f.SpaceID, f.Root, f.Folder, f.FolderID, f.Token, f.Title, f.Expires, f.ByteLimit, time.Now().UnixMilli())
	if err == nil {
		f.ID, err = res.LastInsertId()
	}
	return err
}

func (s *TransferStore) FileRequests(ctx context.Context, owner, spaceID int64, folder string) ([]FileRequest, error) {
	return s.listOpenFileRequests(ctx, "owner=? AND space_id=? AND folder=?", owner, spaceID, folder)
}

func (s *TransferStore) OwnerFileRequests(ctx context.Context, owner, spaceID int64) ([]FileRequest, error) {
	return s.listOpenFileRequests(ctx, "owner=? AND space_id=?", owner, spaceID)
}

func (s *TransferStore) UnboundFileRequests(ctx context.Context) ([]FileRequest, error) {
	return s.listOpenFileRequests(ctx, "folder_id=''")
}

func (s *TransferStore) BindFileRequestFolder(ctx context.Context, id int64, folderID string) (string, error) {
	var boundID string
	err := s.db.QueryRowContext(ctx, `UPDATE file_requests SET folder_id=CASE WHEN folder_id='' THEN ? ELSE folder_id END
 WHERE id=? AND closed=0 RETURNING folder_id`, folderID, id).Scan(&boundID)
	return boundID, err
}

func (s *TransferStore) DeleteInactiveFileRequests(ctx context.Context, now int64) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM file_requests WHERE (closed=1 OR expires<=?)
 AND NOT EXISTS (SELECT 1 FROM file_request_uploads WHERE request_id=file_requests.id)`, now)
	return err
}

func (s *TransferStore) listOpenFileRequests(ctx context.Context, filter string, args ...any) ([]FileRequest, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT "+requestColumns+" FROM file_requests WHERE "+filter+" AND closed=0 AND expires>? ORDER BY id DESC", append(args, time.Now().Unix())...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []FileRequest{}
	for rows.Next() {
		f, err := scanFileRequest(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, *f)
	}
	return list, rows.Err()
}

func (s *TransferStore) FileRequestForToken(ctx context.Context, token string) (*FileRequest, error) {
	return scanFileRequest(s.db.QueryRowContext(ctx, "SELECT "+requestColumns+" FROM file_requests WHERE token=? AND closed=0 AND expires>?", token, time.Now().Unix()))
}

func (s *TransferStore) CloseFileRequest(ctx context.Context, id, owner, spaceID int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var closedAt int64
	if err := tx.QueryRowContext(ctx, `UPDATE file_requests SET closed=1,token='closed:'||id
 WHERE id=? AND owner=? AND space_id=? AND closed=0 AND expires>unixepoch() RETURNING unixepoch()`, id, owner, spaceID).Scan(&closedAt); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, archiveFileRequestsSQL+`?,? FROM file_requests f JOIN space s ON s.id=f.space_id JOIN users u ON u.id=f.owner WHERE f.id=?`,
		closedAt, ShareRevoked, id); err != nil {
		return err
	}
	return tx.Commit()
}

const archiveFileRequestsSQL = `INSERT INTO share_history(kind,share_id,owner,space_id,space_name,name,item_count,byte_count,closed_at,reason)
 SELECT 'request',f.id,f.owner,f.space_id,s.space_name,f.title,f.received_files,f.received,`

// ExpireFileRequests with owner=0 runs maintenance across all accounts.
func (s *TransferStore) ExpireFileRequests(ctx context.Context, now, owner int64) error {
	expired := `f.closed=0 AND f.expires<=?`
	args := []any{now}
	if owner != 0 {
		expired += ` AND f.owner=?`
		args = append(args, owner)
		var due bool
		if err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM file_requests f WHERE `+expired+`)`, args...).Scan(&due); err != nil || !due {
			return err
		}
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	archiveArgs := append([]any{ShareExpired, now - shareHistorySeconds}, args...)
	if _, err := tx.ExecContext(ctx, archiveFileRequestsSQL+`f.expires,? FROM file_requests f JOIN space s ON s.id=f.space_id JOIN users u ON u.id=f.owner
 WHERE f.expires>? AND `+expired, archiveArgs...); err != nil {
		return err
	}
	if owner == 0 {
		expired = `f.closed=0 AND (f.expires<=?
 OR NOT EXISTS(SELECT 1 FROM users WHERE id=f.owner)
 OR NOT EXISTS(SELECT 1 FROM space WHERE id=f.space_id))`
	}
	if _, err := tx.ExecContext(ctx, `UPDATE file_requests AS f SET closed=1,token='closed:'||id WHERE `+expired, args...); err != nil {
		return err
	}
	return tx.Commit()
}

var ErrFileRequestFull = errors.New("file request capacity unavailable")

// Both the upload record and its share of the request's byte limit must commit together.
func (s *TransferStore) StartFileRequestUpload(ctx context.Context, u *UploadSession) error {
	data, err := json.Marshal(u)
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "INSERT INTO upload_sessions(id,stage_path,expires,snapshot) VALUES(?,?,?,?)", u.ID, u.Stage, u.Expires, data); err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, `INSERT INTO file_request_uploads(upload_id,request_id,size)
 SELECT ?,id,? FROM file_requests WHERE id=? AND closed=0 AND expires>?
 AND ? <= byte_limit-received-(SELECT COALESCE(SUM(size),0) FROM file_request_uploads WHERE request_id=file_requests.id)
 AND (SELECT COUNT(*) FROM file_request_uploads WHERE request_id=file_requests.id)<MIN(32,10000-received_files)`, u.ID, u.Size, u.RequestID, time.Now().Unix(), u.Size)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrFileRequestFull
	}
	return tx.Commit()
}

func (s *TransferStore) InactiveRequestUploads(ctx context.Context, now int64) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT u.upload_id FROM file_request_uploads u LEFT JOIN file_requests f ON f.id=u.request_id WHERE f.id IS NULL OR f.closed=1 OR f.expires<=?`, now)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}
