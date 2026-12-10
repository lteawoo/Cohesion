package externalstorage

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"
)

const driveFolderMIME = "application/vnd.google-apps.folder"
const driveFileFields = "id,name,mimeType,parents,size,modifiedTime,trashed,capabilities(canDownload)"

type googleFile struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	MIME     string    `json:"mimeType"`
	Parents  []string  `json:"parents"`
	Size     string    `json:"size"`
	Modified time.Time `json:"modifiedTime"`
	Trashed  bool      `json:"trashed"`
	Caps     struct {
		Download bool `json:"canDownload"`
	} `json:"capabilities"`
}

func (g *googleClient) token(ctx context.Context, data url.Values) (googleToken, error) {
	data.Set("client_id", g.config.ClientID)
	data.Set("client_secret", g.config.ClientSecret)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, g.tokenURL, strings.NewReader(data.Encode()))
	if err != nil {
		return googleToken{}, ErrUnavailable
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reply, err := g.http.Do(req)
	if err != nil {
		return googleToken{}, ErrUnavailable
	}
	defer reply.Body.Close()
	if reply.StatusCode != http.StatusOK {
		if reply.StatusCode < 500 && reply.StatusCode != 429 {
			return googleToken{}, ErrAuth
		}
		return googleToken{}, ErrUnavailable
	}
	var token googleToken
	if err := json.NewDecoder(io.LimitReader(reply.Body, 1<<20)).Decode(&token); err != nil || token.Access == "" {
		return googleToken{}, ErrAuth
	}
	return token, nil
}

func (g *googleClient) request(ctx context.Context, access, resource string, query url.Values, streaming bool) (io.ReadCloser, error) {
	target := g.apiURL + resource
	if len(query) != 0 {
		target += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, ErrInvalid
	}
	req.Header.Set("Authorization", "Bearer "+access)
	client := g.http
	if streaming {
		copy := *client
		copy.Timeout = 0
		client = &copy
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, ErrUnavailable
	}
	if res.StatusCode == http.StatusOK {
		return res.Body, nil
	}
	res.Body.Close()
	switch res.StatusCode {
	case http.StatusUnauthorized:
		return nil, ErrAuth
	case http.StatusForbidden:
		return nil, fs.ErrPermission
	case http.StatusNotFound:
		return nil, fs.ErrNotExist
	default:
		return nil, ErrUnavailable
	}
}

func (g *googleClient) decode(ctx context.Context, access, resource string, query url.Values, into any) error {
	body, err := g.request(ctx, access, resource, query, false)
	if err != nil {
		return err
	}
	defer body.Close()
	if err := json.NewDecoder(io.LimitReader(body, 8<<20)).Decode(into); err != nil {
		return ErrUnavailable
	}
	return nil
}

func (g *googleClient) account(ctx context.Context, access string) (googleAccount, error) {
	var response struct{ User googleAccount }
	err := g.decode(ctx, access, "/about", url.Values{"fields": {"user(permissionId,emailAddress)"}}, &response)
	if err == nil && (response.User.ID == "" || response.User.Email == "") {
		err = ErrAuth
	}
	return response.User, err
}

func (g *googleClient) access(ctx context.Context, refresh string) (string, error) {
	token, err := g.token(ctx, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {refresh}})
	return token.Access, err
}

func validDriveID(id string) bool {
	return id != "" && len(id) <= 256 && strings.IndexFunc(id, func(r rune) bool {
		return r != '-' && r != '_' && !(r >= 'a' && r <= 'z') && !(r >= 'A' && r <= 'Z') && !(r >= '0' && r <= '9')
	}) < 0
}

func googlePart(file googleFile) string {
	return file.ID + "~" + base64.RawURLEncoding.EncodeToString([]byte(file.Name))
}

func googleEntry(file googleFile, prefix string) Entry {
	size, err := strconv.ParseInt(file.Size, 10, 64)
	if err != nil {
		size = -1
	}
	return Entry{Name: file.Name, Path: path.Join(prefix, googlePart(file)), Size: size, IsDir: file.MIME == driveFolderMIME, ModTime: file.Modified}
}

func (g *googleClient) file(ctx context.Context, access, id string) (googleFile, error) {
	var file googleFile
	if !validDriveID(id) {
		return file, ErrInvalid
	}
	err := g.decode(ctx, access, "/files/"+id, url.Values{"fields": {driveFileFields}}, &file)
	if err == nil && (file.Trashed || !validDriveID(file.ID)) {
		err = fs.ErrNotExist
	}
	return file, err
}

func (g *googleClient) target(ctx context.Context, access, root, relative string) (googleFile, error) {
	current, err := g.file(ctx, access, root)
	if err != nil || relative == "" {
		return current, err
	}
	segments := strings.Split(relative, "/")
	if len(segments) > 64 {
		return googleFile{}, ErrInvalid
	}
	for _, segment := range segments {
		id, name, ok := strings.Cut(segment, "~")
		if !ok || !validDriveID(id) || name == "" || current.MIME != driveFolderMIME {
			return googleFile{}, ErrInvalid
		}
		next, err := g.file(ctx, access, id)
		if err != nil {
			return googleFile{}, err
		}
		if googlePart(next) != segment {
			return googleFile{}, fs.ErrNotExist
		}
		inParent := false
		for _, parent := range next.Parents {
			if parent == current.ID {
				inParent = true
				break
			}
		}
		if !inParent {
			return googleFile{}, fs.ErrPermission
		}
		current = next
	}
	return current, nil
}

func (g *googleClient) resolveFolder(ctx context.Context, refresh, selected string) (string, error) {
	access, err := g.access(ctx, refresh)
	if err != nil {
		return "", err
	}
	root, err := g.target(ctx, access, "root", selected)
	if err != nil {
		return "", err
	}
	if root.MIME != driveFolderMIME {
		return "", ErrInvalid
	}
	return root.ID, nil
}

func (g *googleClient) list(ctx context.Context, refresh, root, relative string) ([]Entry, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	access, err := g.access(ctx, refresh)
	if err != nil {
		return nil, err
	}
	folder, err := g.target(ctx, access, root, relative)
	if err != nil {
		return nil, err
	}
	if folder.MIME != driveFolderMIME {
		return nil, ErrInvalid
	}
	out := []Entry{}
	query := url.Values{
		"q":        {fmt.Sprintf("'%s' in parents and trashed = false", folder.ID)},
		"fields":   {"nextPageToken,files(" + driveFileFields + ")"},
		"pageSize": {"500"},
	}
	seen := make(map[string]struct{})
	for {
		var result struct {
			Next  string       `json:"nextPageToken"`
			Files []googleFile `json:"files"`
		}
		if err := g.decode(ctx, access, "/files", query, &result); err != nil {
			return nil, err
		}
		for _, file := range result.Files {
			if validDriveID(file.ID) && file.Name != "" && !file.Trashed &&
				(file.MIME == driveFolderMIME || (file.Caps.Download && !strings.HasPrefix(file.MIME, "application/vnd.google-apps."))) {
				out = append(out, googleEntry(file, relative))
			}
		}
		if result.Next == "" {
			return out, nil
		}
		if _, repeated := seen[result.Next]; repeated {
			return nil, ErrUnavailable
		}
		seen[result.Next] = struct{}{}
		query.Set("pageToken", result.Next)
	}
}

func (g *googleClient) open(ctx context.Context, refresh, root, relative string) (*ReadFile, error) {
	if relative == "" {
		return nil, ErrInvalid
	}
	access, err := g.access(ctx, refresh)
	if err != nil {
		return nil, err
	}
	file, err := g.target(ctx, access, root, relative)
	if err != nil {
		return nil, err
	}
	if !file.Caps.Download || strings.HasPrefix(file.MIME, "application/vnd.google-apps.") {
		return nil, fs.ErrPermission
	}
	body, err := g.request(ctx, access, "/files/"+file.ID, url.Values{"alt": {"media"}}, true)
	if err != nil {
		return nil, err
	}
	return &ReadFile{Entry: googleEntry(file, ""), ReadCloser: body}, nil
}
