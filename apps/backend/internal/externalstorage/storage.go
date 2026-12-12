package externalstorage

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"sync"
	"sync/atomic"
	"time"
)

type Kind string

const (
	SMB Kind = "smb"
)

type Config struct {
	Name     string `json:"name"`
	Host     string `json:"host"`
	Share    string `json:"share"`
	Username string `json:"username"`
	Domain   string `json:"domain"`
	Password string `json:"password"`
}

type Connection struct {
	ID          int64    `json:"id"`
	Kind        Kind     `json:"kind"`
	Name        string   `json:"name"`
	Host        string   `json:"host,omitempty"`
	Share       string   `json:"share,omitempty"`
	Username    string   `json:"username,omitempty"`
	Domain      string   `json:"domain,omitempty"`
	Paused      bool     `json:"paused"`
	LastSuccess int64    `json:"lastSuccess"`
	Spaces      []string `json:"spaces"`
	secret      []byte
}

type Entry struct {
	Name    string    `json:"name"`
	Path    string    `json:"path"`
	IsDir   bool      `json:"isDir"`
	Size    int64     `json:"size"`
	ModTime time.Time `json:"modTime"`
}

type Source struct {
	ConnectionID int64
	Root         string
}

var (
	ErrInvalid     = errors.New("invalid_storage_selection")
	ErrUnavailable = errors.New("storage_unavailable")
	ErrAuth        = errors.New("storage_authentication_failed")
	ErrPaused      = errors.New("storage_paused")
	ErrConflict    = errors.New("space_name_in_use")
)

type Manager struct {
	db          *sql.DB
	key         cipher.AEAD
	google      atomic.Pointer[googleClient]
	googleSetup sync.Mutex
}

func New(db *sql.DB, secret string) (*Manager, error) {
	key := sha256.Sum256([]byte(secret))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &Manager{db: db, key: aead}, nil
}

func (m *Manager) seal(value string) []byte {
	nonce := make([]byte, m.key.NonceSize())
	rand.Read(nonce)
	return m.key.Seal(nonce, nonce, []byte(value), nil)
}

func (m *Manager) unseal(value []byte) (string, error) {
	n := m.key.NonceSize()
	if len(value) < n {
		return "", ErrAuth
	}
	plain, err := m.key.Open(nil, value[:n], value[n:], nil)
	if err != nil {
		return "", ErrAuth
	}
	return string(plain), nil
}

func (m *Manager) config(connection Connection) (Config, error) {
	secret, err := m.unseal(connection.secret)
	if err != nil {
		return Config{}, err
	}
	return Config{
		Name: connection.Name, Host: connection.Host, Share: connection.Share,
		Username: connection.Username, Domain: connection.Domain, Password: secret,
	}, nil
}

const connectionFields = "id, kind, name, host, share_name, username, domain, secret, paused, last_success"

func scanConnection(row interface{ Scan(...any) error }) (Connection, error) {
	var c Connection
	err := row.Scan(&c.ID, &c.Kind, &c.Name, &c.Host, &c.Share, &c.Username, &c.Domain, &c.secret, &c.Paused, &c.LastSuccess)
	if errors.Is(err, sql.ErrNoRows) {
		err = fs.ErrNotExist
	}
	return c, err
}

func (m *Manager) get(ctx context.Context, id int64) (Connection, error) {
	return scanConnection(m.db.QueryRowContext(ctx, "SELECT "+connectionFields+" FROM external_storage_connections WHERE id = ?", id))
}

func (m *Manager) List(ctx context.Context) ([]Connection, error) {
	rows, err := m.db.QueryContext(ctx, "SELECT "+connectionFields+" FROM external_storage_connections ORDER BY name, id")
	if err != nil {
		return nil, err
	}
	out := []Connection{}
	for rows.Next() {
		item, err := scanConnection(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		item.Spaces = []string{}
		out = append(out, item)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}

	owners, err := m.db.QueryContext(ctx, `SELECT b.connection_id, s.space_name FROM external_space_sources b
		JOIN space s ON s.id = b.space_id ORDER BY s.space_name`)
	if err != nil {
		return nil, err
	}
	defer owners.Close()
	names := make(map[int64][]string)
	for owners.Next() {
		var id int64
		var name string
		if err := owners.Scan(&id, &name); err != nil {
			return nil, err
		}
		names[id] = append(names[id], name)
	}
	for i := range out {
		if values := names[out[i].ID]; values != nil {
			out[i].Spaces = values
		}
	}
	return out, owners.Err()
}

func insertSMB(ctx context.Context, tx *sql.Tx, config Config, secret []byte) (int64, error) {
	result, err := tx.ExecContext(ctx, `INSERT INTO external_storage_connections
		(kind, name, host, share_name, username, domain, secret, last_success)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, SMB, config.Name, config.Host, config.Share, config.Username, config.Domain, secret, time.Now().Unix())
	if err != nil {
		return 0, err
	}
	return result.LastInsertId()
}

func (m *Manager) CreateConnection(ctx context.Context, config Config) (int64, error) {
	if _, err := m.BrowseSMB(ctx, config, ""); err != nil {
		return 0, err
	}
	tx, err := m.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	id, err := insertSMB(ctx, tx, config, m.seal(config.Password))
	if err != nil {
		return 0, err
	}
	return id, tx.Commit()
}

func (m *Manager) SetPaused(ctx context.Context, id int64, paused bool) error {
	if _, err := m.get(ctx, id); err != nil {
		return err
	}
	_, err := m.db.ExecContext(ctx, "UPDATE external_storage_connections SET paused = ? WHERE id = ?", paused, id)
	return err
}

func (m *Manager) UpdatePassword(ctx context.Context, id int64, password string) error {
	c, err := m.get(ctx, id)
	if err != nil {
		return err
	}
	if c.Kind != SMB {
		return ErrInvalid
	}
	config := Config{Name: c.Name, Host: c.Host, Share: c.Share, Username: c.Username, Domain: c.Domain, Password: password}
	if _, err := m.BrowseSMB(ctx, config, ""); err != nil {
		return err
	}
	_, err = m.db.ExecContext(ctx, "UPDATE external_storage_connections SET secret = ?, last_success = ? WHERE id = ?",
		m.seal(password), time.Now().Unix(), id)
	return err
}

func (m *Manager) CreateSMBSpace(ctx context.Context, name, root string, id int64, config *Config) (int64, error) {
	if (id > 0) == (config != nil) {
		return 0, ErrInvalid
	}
	if config != nil {
		if _, err := m.BrowseSMB(ctx, *config, root); err != nil {
			return 0, err
		}
	} else if _, err := m.BrowseConnection(ctx, id, root); err != nil {
		return 0, err
	}

	tx, err := m.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if config != nil {
		id, err = insertSMB(ctx, tx, *config, m.seal(config.Password))
		if err != nil {
			return 0, err
		}
	} else {
		var paused bool
		var kind Kind
		if err := tx.QueryRowContext(ctx, "SELECT paused, kind FROM external_storage_connections WHERE id = ?", id).Scan(&paused, &kind); err != nil {
			return 0, err
		}
		if paused || kind != SMB {
			return 0, ErrInvalid
		}
	}
	return createSpace(ctx, tx, name, SMB, id, root)
}

func createSpace(ctx context.Context, tx *sql.Tx, name string, kind Kind, id int64, root string) (int64, error) {
	const invalidLocalPath = "\x00"
	result, err := tx.ExecContext(ctx, `INSERT INTO space (space_name, space_path, source_kind)
		SELECT ?, ?, ? WHERE NOT EXISTS (SELECT 1 FROM space WHERE space_name = ?)`, name, invalidLocalPath, kind, name)
	if err != nil {
		return 0, err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, err
	}
	if affected == 0 {
		return 0, ErrConflict
	}
	spaceID, err := result.LastInsertId()
	if err != nil {
		return 0, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO external_space_sources (space_id, connection_id, root) VALUES (?, ?, ?)`,
		spaceID, id, root); err != nil {
		return 0, err
	}
	return spaceID, tx.Commit()
}

func (m *Manager) source(ctx context.Context, spaceID int64) (Source, error) {
	var source Source
	err := m.db.QueryRowContext(ctx, "SELECT connection_id, root FROM external_space_sources WHERE space_id = ?", spaceID).
		Scan(&source.ConnectionID, &source.Root)
	if errors.Is(err, sql.ErrNoRows) {
		err = fs.ErrNotExist
	}
	return source, err
}

func (m *Manager) BrowseConnection(ctx context.Context, id int64, relative string) ([]Entry, error) {
	c, err := m.get(ctx, id)
	if err != nil {
		return nil, err
	}
	if c.Paused {
		return nil, ErrPaused
	}
	root := ""
	if c.Kind == GoogleDrive {
		root = "root"
	}
	return m.list(ctx, c, relative, root)
}

func (m *Manager) Browse(ctx context.Context, spaceID int64, relative string) ([]Entry, error) {
	source, err := m.source(ctx, spaceID)
	if err != nil {
		return nil, err
	}
	c, err := m.get(ctx, source.ConnectionID)
	if err != nil {
		return nil, err
	}
	if c.Paused {
		return nil, ErrPaused
	}
	return m.list(ctx, c, relative, source.Root)
}

func (m *Manager) list(ctx context.Context, c Connection, relative, root string) ([]Entry, error) {
	config, err := m.config(c)
	if err != nil {
		return nil, err
	}
	var entries []Entry
	if c.Kind == GoogleDrive {
		google := m.google.Load()
		if google == nil {
			return nil, ErrUnavailable
		}
		entries, err = google.list(ctx, config.Password, root, relative)
	} else {
		entries, err = listSMB(ctx, config, root, relative)
	}
	if err != nil {
		return nil, err
	}
	_, err = m.db.ExecContext(ctx, "UPDATE external_storage_connections SET last_success = ? WHERE id = ?", time.Now().Unix(), c.ID)
	return entries, err
}

func (m *Manager) BrowseSMB(ctx context.Context, config Config, relative string) ([]Entry, error) {
	return listSMB(ctx, config, "", relative)
}

type ReadFile struct {
	Entry
	io.ReadCloser
}

func (m *Manager) Open(ctx context.Context, spaceID int64, relative string) (*ReadFile, error) {
	source, err := m.source(ctx, spaceID)
	if err != nil {
		return nil, err
	}
	c, err := m.get(ctx, source.ConnectionID)
	if err != nil {
		return nil, err
	}
	if c.Paused {
		return nil, ErrPaused
	}
	if c.Kind != SMB && c.Kind != GoogleDrive {
		return nil, fmt.Errorf("storage kind %q: %w", c.Kind, ErrInvalid)
	}
	config, err := m.config(c)
	if err != nil {
		return nil, err
	}
	if c.Kind == GoogleDrive {
		google := m.google.Load()
		if google == nil {
			return nil, ErrUnavailable
		}
		return google.open(ctx, config.Password, source.Root, relative)
	}
	return openSMB(ctx, config, source.Root, relative)
}
