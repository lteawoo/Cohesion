package externalstorage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"slices"
	"time"
)

var (
	ErrGoogleOAuthFile       = errors.New("invalid_google_oauth_file")
	ErrGoogleOAuthCallback   = errors.New("invalid_google_oauth_callback")
	ErrGoogleOAuthConfigured = errors.New("google_oauth_already_configured")
)

type GoogleSetupStatus string

const (
	GoogleSetupRequired GoogleSetupStatus = "required"
	GoogleSetupSaved    GoogleSetupStatus = "saved"
	GoogleSetupEnv      GoogleSetupStatus = "server_managed"
)

type GoogleSetup struct {
	Status      GoogleSetupStatus `json:"status"`
	CallbackURL string            `json:"callbackUrl,omitempty"`
}

type googleWebClient struct {
	GoogleOAuthConfig
	RedirectURIs []string `json:"redirect_uris"`
}

func parseGoogleWebClient(data []byte) (googleWebClient, error) {
	var document struct {
		Web googleWebClient `json:"web"`
	}
	if err := json.Unmarshal(data, &document); err != nil ||
		document.Web.ClientID == "" || document.Web.ClientSecret == "" {
		return googleWebClient{}, ErrGoogleOAuthFile
	}
	return document.Web, nil
}

func GoogleConfigFromFile(path, redirectURI string) (GoogleOAuthConfig, error) {
	if path == "" {
		return GoogleOAuthConfig{}, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return GoogleOAuthConfig{}, err
	}
	web, err := parseGoogleWebClient(data)
	if err != nil {
		return GoogleOAuthConfig{}, err
	}
	web.RedirectURI = redirectURI
	return web.GoogleOAuthConfig, nil
}

func newGoogleClient(config GoogleOAuthConfig, status GoogleSetupStatus) (*googleClient, error) {
	if config.ClientID == "" || config.ClientSecret == "" {
		return nil, ErrGoogleOAuthFile
	}
	callback, err := url.Parse(config.RedirectURI)
	if err != nil || callback.User != nil || callback.Hostname() == "" ||
		callback.Path != GoogleCallback || callback.EscapedPath() != GoogleCallback ||
		callback.ForceQuery || callback.RawQuery != "" || callback.Fragment != "" ||
		(callback.Scheme != "https" && !(callback.Scheme == "http" && callback.Hostname() == "localhost")) {
		return nil, ErrGoogleOAuthCallback
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.ResponseHeaderTimeout = 15 * time.Second
	return &googleClient{
		config: config, setup: status,
		http:     &http.Client{Transport: transport, Timeout: 20 * time.Second},
		tokenURL: "https://oauth2.googleapis.com/token", apiURL: "https://www.googleapis.com/drive/v3",
		flows: make(map[string]googleFlow),
	}, nil
}

func (m *Manager) InitializeGoogle(ctx context.Context, config GoogleOAuthConfig) error {
	status := GoogleSetupEnv
	if config == (GoogleOAuthConfig{}) {
		status = GoogleSetupSaved
		var secret []byte
		err := m.db.QueryRowContext(ctx, `SELECT client_id, client_secret, callback_url FROM external_storage_google_oauth WHERE id = 1`).
			Scan(&config.ClientID, &secret, &config.RedirectURI)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		config.ClientSecret, err = m.unseal(secret)
		if err != nil {
			return err
		}
	}
	google, err := newGoogleClient(config, status)
	if err != nil {
		return err
	}
	m.google.Store(google)
	return nil
}

func (m *Manager) GoogleEnabled() bool {
	return m.google.Load() != nil
}

func (m *Manager) GoogleSetup() GoogleSetup {
	if google := m.google.Load(); google != nil {
		return GoogleSetup{Status: google.setup, CallbackURL: google.config.RedirectURI}
	}
	return GoogleSetup{Status: GoogleSetupRequired}
}

func (m *Manager) SaveGoogleSetup(ctx context.Context, document []byte, callbackURL string) (GoogleSetup, error) {
	m.googleSetup.Lock()
	defer m.googleSetup.Unlock()
	if m.GoogleEnabled() {
		return GoogleSetup{}, ErrGoogleOAuthConfigured
	}
	web, err := parseGoogleWebClient(document)
	if err != nil {
		return GoogleSetup{}, err
	}
	if len(web.RedirectURIs) > 0 && !slices.Contains(web.RedirectURIs, callbackURL) {
		return GoogleSetup{}, ErrGoogleOAuthCallback
	}
	web.RedirectURI = callbackURL
	google, err := newGoogleClient(web.GoogleOAuthConfig, GoogleSetupSaved)
	if err != nil {
		return GoogleSetup{}, err
	}
	result, err := m.db.ExecContext(ctx, `INSERT INTO external_storage_google_oauth (id, client_id, client_secret, callback_url)
		VALUES (1, ?, ?, ?) ON CONFLICT(id) DO NOTHING`, web.ClientID, m.seal(web.ClientSecret), callbackURL)
	if err != nil {
		return GoogleSetup{}, err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return GoogleSetup{}, err
	}
	if count == 0 {
		return GoogleSetup{}, ErrGoogleOAuthConfigured
	}
	m.google.Store(google)
	return m.GoogleSetup(), nil
}
