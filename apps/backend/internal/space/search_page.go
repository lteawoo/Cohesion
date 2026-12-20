package space

import (
	"cmp"
	"strings"
)

type SearchOptions struct {
	Query, Sort, Folder, Kind, Ext string
	SpaceID                        int64
	MinSize, MaxSize, From, Until  *int64
	After                          *SearchPosition `json:"-"`
}

type SearchPosition struct {
	Number          int64
	Text            string
	SpaceName, Path string
	SpaceID         int64
}

func (o SearchOptions) Position(r SearchIndexResult) SearchPosition {
	p := SearchPosition{SpaceID: r.SpaceID, SpaceName: r.SpaceName, Path: r.Path}
	name := strings.ToLower(r.Name)
	switch strings.TrimPrefix(o.Sort, "-") {
	case "size":
		p.Number = r.Size
	case "modTime":
		p.Number = r.ModTime.Unix()
	case "name":
		p.Text = name
	default:
		if name == o.Query {
			p.Number = 0
		} else if strings.HasPrefix(name, o.Query) {
			p.Number = 1
		} else {
			p.Number = 2
		}
	}
	return p
}

func (o SearchOptions) Compare(a, b SearchPosition) int {
	primary := cmp.Or(cmp.Compare(a.Number, b.Number), strings.Compare(a.Text, b.Text))
	if strings.HasPrefix(o.Sort, "-") {
		primary = -primary
	}
	return cmp.Or(primary, strings.Compare(a.SpaceName, b.SpaceName), strings.Compare(a.Path, b.Path), cmp.Compare(a.SpaceID, b.SpaceID))
}

func (o SearchOptions) Matches(r SearchIndexResult) bool {
	if o.Folder != "" && !strings.HasPrefix(r.Path, o.Folder+"/") {
		return false
	}
	if o.Kind == "folder" && !r.IsDir || o.Kind == "file" && r.IsDir {
		return false
	}
	if o.Ext != "" && (r.IsDir || !strings.HasSuffix(strings.ToLower(r.Name), "."+o.Ext)) {
		return false
	}
	if o.MinSize != nil && r.Size < *o.MinSize || o.MaxSize != nil && r.Size > *o.MaxSize {
		return false
	}
	if o.From != nil && r.ModTime.Unix() < *o.From || o.Until != nil && r.ModTime.Unix() >= *o.Until {
		return false
	}
	return o.After == nil || o.Compare(o.Position(r), *o.After) > 0
}
