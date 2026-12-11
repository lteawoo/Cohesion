package externalstorage

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

const GoogleDrive Kind = "google_drive"
const GoogleCallback = "/api/external-storage/google/callback"
const googleScope = "https://www.googleapis.com/auth/drive.readonly"

var ErrOAuthPending = errors.New("storage_oauth_pending")

type GoogleOAuthConfig struct {
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret"`
	RedirectURI  string
}

type googleClient struct {
	config   GoogleOAuthConfig
	http     *http.Client
	tokenURL string
	apiURL   string
	mu       sync.Mutex
	flows    map[string]googleFlow
}

type googleFlow struct {
	actor        int64
	connectionID int64
	name         string
	verifier     string
	expires      time.Time
	refresh      string
	account      googleAccount
	failure      error
}

type googleAccount struct {
	ID    string `json:"permissionId"`
	Email string `json:"emailAddress"`
}

type googleToken struct {
	Access  string `json:"access_token"`
	Refresh string `json:"refresh_token"`
	Scope   string `json:"scope"`
}

func GoogleConfigFromFile(path, redirectURI string) (GoogleOAuthConfig, error) {
	var config GoogleOAuthConfig
	if path == "" {
		return config, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return config, err
	}
	var file struct {
		Web GoogleOAuthConfig `json:"web"`
	}
	if err := json.Unmarshal(data, &file); err != nil {
		return config, err
	}
	config = file.Web
	config.RedirectURI = redirectURI
	return config, nil
}

func (m *Manager) ConfigureGoogle(config GoogleOAuthConfig) error {
	if config == (GoogleOAuthConfig{}) {
		return nil
	}
	callback, err := url.Parse(config.RedirectURI)
	if err != nil || config.ClientID == "" || config.ClientSecret == "" || callback.User != nil ||
		callback.Host == "" || callback.Path != GoogleCallback || callback.RawQuery != "" || callback.Fragment != "" ||
		(callback.Scheme != "https" && !(callback.Scheme == "http" && callback.Hostname() == "localhost")) {
		return ErrInvalid
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.ResponseHeaderTimeout = 15 * time.Second
	m.google = &googleClient{
		config: config, http: &http.Client{Transport: transport, Timeout: 20 * time.Second},
		tokenURL: "https://oauth2.googleapis.com/token", apiURL: "https://www.googleapis.com/drive/v3",
		flows: make(map[string]googleFlow),
	}
	return nil
}

func (m *Manager) GoogleEnabled() bool {
	return m.google != nil
}

func randomURLToken() string {
	var value [32]byte
	rand.Read(value[:])
	return base64.RawURLEncoding.EncodeToString(value[:])
}

func (m *Manager) StartGoogle(ctx context.Context, actor, connectionID int64, name string) (string, string, error) {
	g := m.google
	if g == nil {
		return "", "", ErrUnavailable
	}
	if connectionID > 0 {
		connection, err := m.get(ctx, connectionID)
		if err != nil {
			return "", "", err
		}
		if connection.Kind != GoogleDrive {
			return "", "", ErrInvalid
		}
		name = connection.Name
	}
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 100 {
		return "", "", ErrInvalid
	}
	state, verifier := randomURLToken(), randomURLToken()
	g.mu.Lock()
	now := time.Now()
	for key, flow := range g.flows {
		if !flow.expires.After(now) {
			delete(g.flows, key)
		}
	}
	if len(g.flows) >= 128 {
		g.mu.Unlock()
		return "", "", ErrUnavailable
	}
	g.flows[state] = googleFlow{actor: actor, connectionID: connectionID, name: name, verifier: verifier, expires: now.Add(10 * time.Minute)}
	g.mu.Unlock()
	challenge := sha256.Sum256([]byte(verifier))
	query := url.Values{
		"client_id": {g.config.ClientID}, "redirect_uri": {g.config.RedirectURI},
		"response_type": {"code"}, "scope": {googleScope}, "access_type": {"offline"},
		"prompt": {"consent"}, "state": {state}, "code_challenge_method": {"S256"},
		"code_challenge": {base64.RawURLEncoding.EncodeToString(challenge[:])},
	}
	return state, "https://accounts.google.com/o/oauth2/v2/auth?" + query.Encode(), nil
}

func (g *googleClient) readFlow(state string, actor int64) (googleFlow, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	f, ok := g.flows[state]
	if !ok || f.actor != actor || !f.expires.After(time.Now()) {
		return googleFlow{}, ErrInvalid
	}
	return f, nil
}

func (m *Manager) CompleteGoogle(ctx context.Context, actor int64, state, code string) error {
	g := m.google
	if g == nil {
		return ErrUnavailable
	}
	g.mu.Lock()
	flow, ok := g.flows[state]
	if !ok || flow.actor != actor || flow.verifier == "" || !flow.expires.After(time.Now()) {
		g.mu.Unlock()
		return ErrInvalid
	}
	verifier := flow.verifier
	flow.verifier = ""
	g.flows[state] = flow
	g.mu.Unlock()

	if code == "" {
		flow.failure = ErrAuth
	} else {
		token, err := g.token(ctx, url.Values{
			"grant_type": {"authorization_code"}, "code": {code}, "code_verifier": {verifier},
			"redirect_uri": {g.config.RedirectURI},
		})
		switch {
		case err != nil:
			flow.failure = err
		case token.Refresh == "" || !strings.Contains(" "+token.Scope+" ", " "+googleScope+" "):
			flow.failure = ErrAuth
		default:
			flow.refresh = token.Refresh
			flow.account, flow.failure = g.account(ctx, token.Access)
		}
	}
	if flow.failure == nil && flow.connectionID > 0 {
		result, err := m.db.ExecContext(ctx, `UPDATE external_storage_connections SET secret = ?, username = ?, last_success = ?
			WHERE id = ? AND kind = ? AND domain = ?`,
			m.seal(flow.refresh), flow.account.Email, time.Now().Unix(), flow.connectionID, GoogleDrive, flow.account.ID)
		if err == nil {
			var count int64
			count, err = result.RowsAffected()
			if err == nil && count != 1 {
				err = ErrAuth
			}
		}
		flow.failure = err
	}
	g.mu.Lock()
	if _, ok := g.flows[state]; ok {
		g.flows[state] = flow
	}
	g.mu.Unlock()
	return flow.failure
}

func (m *Manager) GoogleStatus(actor int64, state string) (bool, error) {
	if m.google == nil {
		return false, ErrUnavailable
	}
	flow, err := m.google.readFlow(state, actor)
	if err != nil {
		return false, err
	}
	return flow.refresh != "" && flow.failure == nil, flow.failure
}

func (m *Manager) googleDraft(actor int64, state string) (googleFlow, error) {
	if m.google == nil {
		return googleFlow{}, ErrUnavailable
	}
	flow, err := m.google.readFlow(state, actor)
	if err != nil {
		return googleFlow{}, err
	}
	if flow.failure != nil {
		return googleFlow{}, flow.failure
	}
	if flow.refresh == "" || flow.connectionID != 0 {
		return googleFlow{}, ErrOAuthPending
	}
	return flow, nil
}

func (m *Manager) BrowseGoogleDraft(ctx context.Context, actor int64, state, path string) ([]Entry, error) {
	flow, err := m.googleDraft(actor, state)
	if err != nil {
		return nil, err
	}
	return m.google.list(ctx, flow.refresh, "root", path)
}

func (m *Manager) insertGoogle(ctx context.Context, tx *sql.Tx, flow googleFlow) (int64, error) {
	result, err := tx.ExecContext(ctx, `INSERT INTO external_storage_connections (kind,name,username,domain,secret,last_success)
		VALUES (?, ?, ?, ?, ?, ?)`, GoogleDrive, flow.name, flow.account.Email, flow.account.ID, m.seal(flow.refresh), time.Now().Unix())
	if err != nil {
		return 0, err
	}
	return result.LastInsertId()
}

func (m *Manager) consumeGoogleDraft(actor int64, state string) (googleFlow, error) {
	flow, err := m.googleDraft(actor, state)
	if err != nil {
		return googleFlow{}, err
	}
	m.google.mu.Lock()
	defer m.google.mu.Unlock()
	if stored, ok := m.google.flows[state]; !ok || stored.refresh != flow.refresh {
		return googleFlow{}, ErrInvalid
	}
	delete(m.google.flows, state)
	return flow, nil
}

func (m *Manager) saveGoogleDraft(ctx context.Context, actor int64, state string, commit func(*sql.Tx, int64) (int64, error)) (int64, error) {
	flow, err := m.consumeGoogleDraft(actor, state)
	if err != nil {
		return 0, err
	}
	defer func() {
		if err != nil && flow.expires.After(time.Now()) {
			m.google.mu.Lock()
			m.google.flows[state] = flow
			m.google.mu.Unlock()
		}
	}()
	tx, err := m.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	id, err := m.insertGoogle(ctx, tx, flow)
	if err != nil {
		return 0, err
	}
	id, err = commit(tx, id)
	return id, err
}

func (m *Manager) CreateGoogleConnection(ctx context.Context, actor int64, state string) (int64, error) {
	return m.saveGoogleDraft(ctx, actor, state, func(tx *sql.Tx, id int64) (int64, error) {
		return id, tx.Commit()
	})
}

func (m *Manager) CreateGoogleSpace(ctx context.Context, actor int64, name, selected, state string, id int64) (int64, error) {
	if m.google == nil {
		return 0, ErrUnavailable
	}
	if (id > 0) == (state != "") {
		return 0, ErrInvalid
	}
	if state != "" {
		flow, err := m.googleDraft(actor, state)
		if err != nil {
			return 0, err
		}
		root, err := m.google.resolveFolder(ctx, flow.refresh, selected)
		if err != nil {
			return 0, err
		}
		return m.saveGoogleDraft(ctx, actor, state, func(tx *sql.Tx, connectionID int64) (int64, error) {
			return createSpace(ctx, tx, name, GoogleDrive, connectionID, root)
		})
	}
	connection, err := m.get(ctx, id)
	if err != nil {
		return 0, err
	}
	if connection.Kind != GoogleDrive {
		return 0, ErrInvalid
	}
	if connection.Paused {
		return 0, ErrPaused
	}
	credentials, err := m.config(connection)
	if err != nil {
		return 0, err
	}
	root, err := m.google.resolveFolder(ctx, credentials.Password, selected)
	if err != nil {
		return 0, err
	}
	tx, err := m.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var paused bool
	if err := tx.QueryRowContext(ctx, "SELECT paused FROM external_storage_connections WHERE id = ?", id).Scan(&paused); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 0, fs.ErrNotExist
		}
		return 0, err
	}
	if paused {
		return 0, ErrPaused
	}
	return createSpace(ctx, tx, name, GoogleDrive, id, root)
}
