package handler

import (
	"bytes"
	"context"
	"image"
	"io"
	"os"
	"strings"

	"github.com/disintegration/imaging"
	_ "golang.org/x/image/webp"

	"taeu.kr/cohesion/internal/platform/web"
)

// Bound simultaneous decoded rasters as well as each image's dimensions.
var imagePreviewSlot = make(chan struct{}, 1)

func renderPreviewImage(ctx context.Context, file *os.File, info os.FileInfo, mime, view string) (string, io.ReadSeeker, *web.Error) {
	source := func() *io.SectionReader { return io.NewSectionReader(file, 0, info.Size()) }
	cfg, _, err := image.DecodeConfig(source())
	if err != nil {
		return "", nil, &web.Error{Code: 415, Message: "Cannot read image dimensions"}
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > 24_000_000/cfg.Height {
		return "", nil, &web.Error{Code: 413, Message: "Image dimensions too large"}
	}
	edge := 1920
	if view == "thumb" {
		edge = 256
	}
	if view == "screen" && info.Size() <= previewOriginalImageLimit && (max(cfg.Width, cfg.Height) <= edge || mime == "image/gif" || mime == "image/webp") {
		return mime, source(), nil
	}
	select {
	case imagePreviewSlot <- struct{}{}:
		defer func() { <-imagePreviewSlot }()
	case <-ctx.Done():
		return "", nil, &web.Error{Code: 408, Message: "Request canceled"}
	}
	img, err := imaging.Decode(source(), imaging.AutoOrientation(true))
	if err != nil {
		return "", nil, &web.Error{Code: 415, Message: "Cannot decode image"}
	}
	scaled := imaging.Fit(img, min(img.Bounds().Dx(), edge), min(img.Bounds().Dy(), edge), imaging.Linear)
	var out bytes.Buffer
	format := imaging.PNG
	if mime == "image/jpeg" {
		format = imaging.JPEG
	}
	if err = imaging.Encode(&out, scaled, format); err != nil {
		return "", nil, &web.Error{Code: 500, Message: "Cannot encode image"}
	}
	return "image/" + strings.ToLower(format.String()), bytes.NewReader(out.Bytes()), nil
}
