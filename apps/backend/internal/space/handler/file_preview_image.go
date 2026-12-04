package handler

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/draw"
	"image/jpeg"
	"io"
	"os"
	"strings"

	"github.com/disintegration/imaging"
	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/tiff"
	_ "golang.org/x/image/webp"

	"taeu.kr/cohesion/internal/libraryindex"
	"taeu.kr/cohesion/internal/platform/web"
)

// Bound simultaneous decoded rasters as well as each image's dimensions.
var imagePreviewSlot = make(chan struct{}, 1)

func imageDimensions(source io.Reader) (image.Config, *web.Error) {
	cfg, format, err := image.DecodeConfig(source)
	if err != nil {
		return image.Config{}, &web.Error{Code: 415, Message: "Cannot read image dimensions", Err: err}
	}
	switch format {
	case "jpeg", "png", "gif", "webp", "bmp", "tiff":
	default:
		return image.Config{}, &web.Error{Code: 415, Message: "Unsupported image format"}
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > 24_000_000/cfg.Height {
		return image.Config{}, &web.Error{Code: 413, Message: "Image dimensions too large"}
	}
	return cfg, nil
}

func renderPreviewImage(ctx context.Context, file *os.File, info os.FileInfo, mime string) (string, io.ReadSeeker, *web.Error) {
	source := io.NewSectionReader(file, 0, info.Size())
	cfg, webErr := imageDimensions(source)
	if webErr != nil {
		return "", nil, webErr
	}
	const edge = 1920
	source.Seek(0, io.SeekStart)
	if info.Size() <= previewOriginalImageLimit && (max(cfg.Width, cfg.Height) <= edge || mime == "image/gif" || mime == "image/webp") {
		return mime, source, nil
	}
	scaled, webErr := scaleImage(ctx, source, edge)
	if webErr != nil {
		return "", nil, webErr
	}
	var out bytes.Buffer
	format := imaging.PNG
	if mime == "image/jpeg" {
		format = imaging.JPEG
	}
	if err := imaging.Encode(&out, scaled, format); err != nil {
		return "", nil, &web.Error{Code: 500, Message: "Cannot encode image"}
	}
	return "image/" + strings.ToLower(format.String()), bytes.NewReader(out.Bytes()), nil
}

func scaleImage(ctx context.Context, source io.Reader, edge int) (image.Image, *web.Error) {
	select {
	case imagePreviewSlot <- struct{}{}:
		defer func() { <-imagePreviewSlot }()
	case <-ctx.Done():
		return nil, &web.Error{Code: 408, Message: "Request canceled", Err: ctx.Err()}
	}
	img, err := imaging.Decode(source, imaging.AutoOrientation(true))
	if err != nil {
		return nil, &web.Error{Code: 415, Message: "Cannot decode image", Err: err}
	}
	return imaging.Fit(img, min(img.Bounds().Dx(), edge), min(img.Bounds().Dy(), edge), imaging.Linear), nil
}

// RenderThumbnail uses the file already pinned by the background worker.
func RenderThumbnail(ctx context.Context, file *os.File) ([]byte, error) {
	switch libraryindex.ThumbnailKindFor(file.Name()) {
	case libraryindex.PDFThumbnail:
		return renderPDFCover(ctx, file)
	case libraryindex.AudioThumbnail:
		return renderAudioCover(ctx, file)
	case libraryindex.DocumentThumbnail:
		return renderDocumentCover(ctx, file)
	case libraryindex.VideoThumbnail:
		return RenderVideoThumbnail(ctx, file)
	case libraryindex.PhotoThumbnail:
		info, err := file.Stat()
		if err != nil {
			return nil, err
		}
		return renderCoverImage(ctx, io.NewSectionReader(file, 0, info.Size()))
	default:
		return nil, libraryindex.ErrNoCover
	}
}

func renderCoverImage(ctx context.Context, source io.ReadSeeker) ([]byte, error) {
	if _, webErr := imageDimensions(source); webErr != nil {
		return nil, photoDecodeError(webErr)
	}
	if _, err := source.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	scaled, webErr := scaleImage(ctx, source, 256)
	if webErr != nil {
		return nil, photoDecodeError(webErr)
	}
	// JPEG has no alpha channel. Composite transparent PNG, GIF and WebP onto white.
	opaque := image.NewRGBA(scaled.Bounds())
	draw.Draw(opaque, opaque.Bounds(), image.White, image.Point{}, draw.Src)
	draw.Draw(opaque, opaque.Bounds(), scaled, scaled.Bounds().Min, draw.Over)
	var out bytes.Buffer
	if err := jpeg.Encode(&out, opaque, &jpeg.Options{Quality: 85}); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func photoDecodeError(webErr *web.Error) error {
	var ioError *os.PathError
	if errors.As(webErr.Err, &ioError) || webErr.Code == 408 {
		return webErr.Err
	}
	reason := libraryindex.FailureDecodeFailed
	switch {
	case webErr.Code == 413:
		reason = libraryindex.FailureTooLarge
	case webErr.Code == 415 && (webErr.Err == nil || errors.Is(webErr.Err, image.ErrFormat)):
		reason = libraryindex.FailureUnsupported
	}
	return errors.Join(reason, libraryindex.ErrUnsupportedThumbnail, webErr)
}
