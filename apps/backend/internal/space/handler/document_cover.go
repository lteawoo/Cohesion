package handler

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/text/collate"
	"golang.org/x/text/language"

	"taeu.kr/cohesion/internal/libraryindex"
)

// Only inspect the package directory and the designated preview part. Source
// artwork, spreadsheets and embedded objects can be much larger than the cover.
func coverArchive(f *os.File) (*zip.Reader, error) {
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	size := info.Size()
	tail := make([]byte, min(size, 65535+22+20))
	if _, err := f.ReadAt(tail, size-int64(len(tail))); err != nil {
		return nil, err
	}
	for i := len(tail) - 22; i >= 0; i-- {
		if string(tail[i:i+4]) != "PK\x05\x06" {
			continue
		}
		end := tail[i:]
		if int(binary.LittleEndian.Uint16(end[20:])) != len(end)-22 {
			continue
		}
		length := int64(binary.LittleEndian.Uint32(end[12:]))
		start := int64(binary.LittleEndian.Uint32(end[16:]))
		records := binary.LittleEndian.Uint16(end[10:])
		zip64 := i >= 20 && string(tail[i-20:i-16]) == "PK\x06\x07"
		if zip64 || records > 16384 || length > 2<<20 || start+length != size-int64(len(end)) || binary.LittleEndian.Uint32(end[4:]) != 0 {
			return nil, libraryindex.FailureTooLarge
		}
		z, err := zip.NewReader(f, size)
		if err != nil {
			return nil, errors.Join(libraryindex.ErrUnsupportedThumbnail, err)
		}
		return z, nil
	}
	// Password-protected Office files can use an opaque compound container.
	return nil, libraryindex.ErrNoCover
}

func coverPart(z *zip.Reader, name string, limit int64) ([]byte, error) {
	var part *zip.File
	for _, entry := range z.File {
		if entry.Name == name {
			if part != nil {
				return nil, libraryindex.ErrNoCover
			}
			part = entry
		}
	}
	if part == nil || !part.Mode().IsRegular() || part.Flags&1 != 0 {
		return nil, libraryindex.ErrNoCover
	}
	if part.UncompressedSize64 > uint64(limit) || part.CompressedSize64 > uint64(limit)+65536 {
		return nil, libraryindex.FailureTooLarge
	}
	r, err := part.Open()
	if err != nil {
		return nil, err
	}
	defer r.Close()
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if int64(len(data)) > limit {
		return nil, libraryindex.FailureTooLarge
	}
	return data, err
}

func packagePath(base, ref string) string {
	u, err := url.Parse(ref)
	if err != nil || u.IsAbs() || u.Host != "" || u.RawQuery != "" || u.Fragment != "" || u.Path == "" || strings.Contains(u.Path, "\\") {
		return ""
	}
	name := path.Join(base, u.Path)
	if strings.HasPrefix(u.Path, "/") {
		name = strings.TrimPrefix(u.Path, "/")
	}
	if !fs.ValidPath(name) || name == "." {
		return ""
	}
	return name
}

func ebookCoverPath(z *zip.Reader) (string, error) {
	data, err := coverPart(z, "META-INF/container.xml", 256<<10)
	if err != nil {
		return "", err
	}
	var container struct {
		Rootfiles []struct {
			Name string `xml:"full-path,attr"`
		} `xml:"rootfiles>rootfile"`
	}
	if err := xml.Unmarshal(data, &container); err != nil {
		return "", errors.Join(libraryindex.ErrUnsupportedThumbnail, err)
	}
	if len(container.Rootfiles) == 0 {
		return "", libraryindex.ErrNoCover
	}
	opf := packagePath("", container.Rootfiles[0].Name)
	if opf == "" {
		return "", libraryindex.ErrNoCover
	}
	data, err = coverPart(z, opf, 1<<20)
	if err != nil {
		return "", err
	}
	var book struct {
		Metadata []struct {
			Name    string `xml:"name,attr"`
			Content string `xml:"content,attr"`
		} `xml:"metadata>meta"`
		Items []struct {
			ID         string `xml:"id,attr"`
			Href       string `xml:"href,attr"`
			Properties string `xml:"properties,attr"`
		} `xml:"manifest>item"`
	}
	if err := xml.Unmarshal(data, &book); err != nil {
		return "", errors.Join(libraryindex.ErrUnsupportedThumbnail, err)
	}
	var coverID string
	for _, tag := range book.Metadata {
		if tag.Name == "cover" {
			coverID = tag.Content
			break
		}
	}
	for _, item := range book.Items {
		if slices.Contains(strings.Fields(item.Properties), "cover-image") || coverID != "" && item.ID == coverID {
			name := packagePath(path.Dir(opf), item.Href)
			if libraryindex.ThumbnailKindFor(name) == libraryindex.PhotoThumbnail {
				return name, nil
			}
		}
	}
	return "", libraryindex.ErrNoCover
}

func comicCoverPath(z *zip.Reader) (string, error) {
	order := collate.New(language.Und, collate.Numeric)
	var first string
	for _, entry := range z.File {
		name := entry.Name
		if !fs.ValidPath(name) || strings.Contains("/"+name, "/.") || strings.Contains("/"+name+"/", "/__MACOSX/") || libraryindex.ThumbnailKindFor(name) != libraryindex.PhotoThumbnail {
			continue
		}
		if first == "" || order.CompareString(name, first) < 0 {
			first = name
		}
	}
	if first == "" {
		return "", libraryindex.ErrNoCover
	}
	return first, nil
}

func officeCoverPath(z *zip.Reader) (string, error) {
	data, err := coverPart(z, "_rels/.rels", 256<<10)
	if err != nil {
		return "", err
	}
	var relationships struct {
		Items []struct {
			Type   string `xml:"Type,attr"`
			Target string `xml:"Target,attr"`
			Mode   string `xml:"TargetMode,attr"`
		} `xml:"Relationship"`
	}
	if err := xml.Unmarshal(data, &relationships); err != nil {
		return "", errors.Join(libraryindex.ErrUnsupportedThumbnail, err)
	}
	for _, item := range relationships.Items {
		if item.Type != "http://schemas.openxmlformats.org/package/2006/relationships/metadata/thumbnail" || strings.EqualFold(item.Mode, "External") {
			continue
		}
		name := packagePath("", item.Target)
		if libraryindex.ThumbnailKindFor(name) == libraryindex.PhotoThumbnail {
			return name, nil
		}
	}
	return "", libraryindex.ErrNoCover
}

func renderDocumentCover(ctx context.Context, f *os.File) ([]byte, error) {
	z, err := coverArchive(f)
	if err != nil {
		return nil, err
	}
	var name string
	switch strings.ToLower(filepath.Ext(f.Name())) {
	case ".odt", ".ods", ".odp", ".ora":
		name = "Thumbnails/thumbnail.png"
	case ".epub":
		name, err = ebookCoverPath(z)
	case ".cbz":
		name, err = comicCoverPath(z)
	case ".kra":
		name = "preview.png"
	default:
		name, err = officeCoverPath(z)
	}
	if err != nil {
		return nil, err
	}
	data, err := coverPart(z, name, 16<<20)
	if err != nil {
		return nil, err
	}
	return renderCoverImage(ctx, bytes.NewReader(data))
}
