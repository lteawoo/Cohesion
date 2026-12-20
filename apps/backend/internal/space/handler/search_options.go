package handler

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io/fs"
	"net/url"
	"strconv"
	"strings"

	"taeu.kr/cohesion/internal/space"
)

type searchCursor struct {
	Conditions string
	Position   space.SearchPosition
}

func searchConditions(o space.SearchOptions) string {
	data, _ := json.Marshal(o)
	sum := sha256.Sum256(data)
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func nextSearchCursor(o space.SearchOptions, last space.SearchIndexResult) string {
	data, _ := json.Marshal(searchCursor{searchConditions(o), o.Position(last)})
	return base64.RawURLEncoding.EncodeToString(data)
}

func parseSearchOptions(v url.Values, query string) (space.SearchOptions, error) {
	o := space.SearchOptions{Query: strings.ToLower(query), Sort: v.Get("sort"), Folder: v.Get("folder"), Kind: v.Get("kind"), Ext: strings.ToLower(strings.TrimPrefix(strings.TrimSpace(v.Get("ext")), "."))}
	invalid := errors.New("invalid search conditions")
	switch o.Sort {
	case "", "relevance", "name", "-name", "size", "-size", "modTime", "-modTime":
	default:
		return o, invalid
	}
	if o.Kind != "" && o.Kind != "folder" && o.Kind != "file" && len(o.Extensions()) == 0 {
		return o, invalid
	}
	if strings.ContainsAny(o.Ext, "/\\\x00") || len(o.Ext) > 128 {
		return o, invalid
	}
	if id := v.Get("spaceId"); id != "" {
		n, err := strconv.ParseInt(id, 10, 64)
		if err != nil || n <= 0 {
			return o, invalid
		}
		o.SpaceID = n
	}
	if o.Folder != "" && (o.SpaceID == 0 || !fs.ValidPath(o.Folder) || o.Folder == "." || strings.ContainsRune(o.Folder, 0)) {
		return o, invalid
	}
	for key, target := range map[string]**int64{"minSize": &o.MinSize, "maxSize": &o.MaxSize, "from": &o.From, "until": &o.Until} {
		if s := v.Get(key); s != "" {
			n, err := strconv.ParseInt(s, 10, 64)
			if err != nil || (n < 0 && (key == "minSize" || key == "maxSize")) {
				return o, invalid
			}
			*target = &n
		}
	}
	if o.MinSize != nil && o.MaxSize != nil && *o.MinSize > *o.MaxSize || o.From != nil && o.Until != nil && *o.From >= *o.Until {
		return o, invalid
	}
	if after := v.Get("after"); after != "" {
		var c searchCursor
		if len(after) > 32768 {
			return o, invalid
		}
		data, err := base64.RawURLEncoding.DecodeString(after)
		if err != nil || json.Unmarshal(data, &c) != nil || c.Conditions != searchConditions(o) || c.Position.SpaceID <= 0 || c.Position.Path == "" {
			return o, invalid
		}
		o.After = &c.Position
	}
	return o, nil
}
