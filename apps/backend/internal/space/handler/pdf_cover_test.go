package handler

import (
	"bytes"
	"context"
	"errors"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"

	"taeu.kr/cohesion/internal/libraryindex"
)

func TestPDFCover(t *testing.T) {
	t.Run("full first page from a scan", func(t *testing.T) {
		f, err := os.Open(filepath.Join("testdata", "pdf-cover", "two-page-scan.pdf"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		data, err := renderPDFCover(t.Context(), f)
		if err != nil {
			t.Fatal(err)
		}
		img, err := jpeg.Decode(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		if b := img.Bounds(); b.Dx() != 192 || b.Dy() != 256 {
			t.Fatal(b)
		}
		r, g, _, _ := img.At(12, 220).RGBA()
		if r <= 2*g {
			t.Fatal("left side did not contain first-page scan")
		}
		r, g, _, _ = img.At(180, 12).RGBA()
		if g <= 2*r {
			t.Fatal("right side did not contain first-page scan")
		}
	})
	t.Run("Korean CID text without an embedded font", func(t *testing.T) {
		if installedPDFFont() == nil {
			t.Skip("host has no supported Korean fallback font")
		}
		f, err := os.Open(filepath.Join("testdata", "pdf-cover", "korean-cid.pdf"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		data, err := renderPDFCover(t.Context(), f)
		if err != nil {
			t.Fatal(err)
		}
		img, err := jpeg.Decode(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		// The fixture has a white background with four Hangul syllables on its only line.
		pixels := 0
		for y := 30; y < 75; y++ {
			for x := 8; x < 150; x++ {
				r, _, _, _ := img.At(x, y).RGBA()
				if r < 0x8000 {
					pixels++
				}
			}
		}
		if pixels < 100 {
			t.Fatalf("missing Korean text: %d dark pixels", pixels)
		}
	})
	t.Run("password requires no cover", func(t *testing.T) {
		f, err := os.Open(filepath.Join("testdata", "pdf-cover", "password.pdf"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		data, err := renderPDFCover(t.Context(), f)
		if !errors.Is(err, libraryindex.ErrNoCover) || len(data) > 0 {
			t.Fatal(len(data), err)
		}
	})
	t.Run("cancelled task", func(t *testing.T) {
		f, err := os.Open(filepath.Join("testdata", "pdf-cover", "two-page-scan.pdf"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		_, err = renderPDFCover(ctx, f)
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	})
}
