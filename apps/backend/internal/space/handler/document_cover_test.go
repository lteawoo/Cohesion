package handler

import (
	"archive/zip"
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/image/bmp"
	"golang.org/x/image/tiff"

	"taeu.kr/cohesion/internal/libraryindex"
)

func TestPackagedDocumentCovers(t *testing.T) {
	picture := func(w, h int) string {
		t.Helper()
		im := image.NewRGBA(image.Rect(0, 0, w, h))
		im.Set(0, 0, color.White)
		var b bytes.Buffer
		if err := png.Encode(&b, im); err != nil {
			t.Fatal(err)
		}
		return b.String()
	}
	portrait := picture(19, 31)
	const relType = "http://schemas.openxmlformats.org/package/2006/relationships/metadata/thumbnail"
	office := map[string]string{"_rels/.rels": `<Relationships><Relationship Type="` + relType + `" Target="/docProps/c%20v.png"/></Relationships>`, "docProps/c v.png": portrait}
	odf := map[string]string{"Thumbnails/thumbnail.png": portrait}
	epub := map[string]string{"META-INF/container.xml": `<container><rootfiles><rootfile full-path="OPS/content.opf"/></rootfiles></container>`, "OPS/content.opf": `<package><manifest><item id="c" href="../images/page.png" properties="cover-image"/></manifest></package>`, "images/page.png": portrait}
	for _, test := range []struct {
		name   string
		files  map[string]string
		absent bool
	}{
		{"a.docx", office, false}, {"a.xlsx", office, false}, {"a.pptx", office, false}, {"a.odp", odf, false}, {"a.odt", odf, false}, {"a.ods", odf, false}, {"a.ora", odf, false}, {"a.kra", map[string]string{"preview.png": portrait}, false}, {"a.epub", epub, false},
		{"a.cbz", map[string]string{"pages/2.png": portrait, "pages/10.png": picture(20, 10), "__MACOSX/1.png": "ignore"}, false},
		{"empty.docx", map[string]string{"word/media/other.png": portrait}, true},
		{"external.docx", map[string]string{"_rels/.rels": `<Relationships><Relationship Type="` + relType + `" Target="https://example.invalid/private.png" TargetMode="External"/></Relationships>`}, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			f, err := os.Create(filepath.Join(t.TempDir(), test.name))
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			z := zip.NewWriter(f)
			for name, body := range test.files {
				part, err := z.Create(name)
				if err != nil {
					t.Fatal(err)
				}
				if _, err = part.Write([]byte(body)); err != nil {
					t.Fatal(err)
				}
			}
			if err := z.Close(); err != nil {
				t.Fatal(err)
			}
			got, err := RenderThumbnail(t.Context(), f)
			if test.absent {
				if !errors.Is(err, libraryindex.ErrNoCover) {
					t.Fatal(err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			im, err := jpeg.DecodeConfig(bytes.NewReader(got))
			if err != nil || im.Width != 19 || im.Height != 31 {
				t.Fatal(im, err)
			}
		})
	}
}

func TestAdditionalRasterCovers(t *testing.T) {
	im := image.NewRGBA(image.Rect(0, 0, 20, 34))
	for _, ext := range []string{".bmp", ".tif", ".tiff"} {
		t.Run(ext, func(t *testing.T) {
			f, err := os.Create(filepath.Join(t.TempDir(), "photo"+ext))
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			if ext == ".bmp" {
				err = bmp.Encode(f, im)
			} else {
				err = tiff.Encode(f, im, nil)
			}
			if err != nil {
				t.Fatal(err)
			}
			data, err := RenderThumbnail(t.Context(), f)
			if err != nil {
				t.Fatal(err)
			}
			cfg, err := jpeg.DecodeConfig(bytes.NewReader(data))
			if err != nil || cfg.Width != 20 || cfg.Height != 34 {
				t.Fatal(cfg, err)
			}
		})
	}
}
