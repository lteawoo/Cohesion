package handler

import (
	"bytes"
	"context"
	"embed"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"io"
	"io/fs"
	"math"
	"os"
	"time"

	pdferrors "github.com/klippa-app/go-pdfium/errors"
	"github.com/klippa-app/go-pdfium/requests"
	"github.com/klippa-app/go-pdfium/webassembly"
	"github.com/tetratelabs/wazero"
	"taeu.kr/cohesion/internal/libraryindex"
)

// Only compiled instructions are shared across PDFs. Each document receives a
// fresh, cancellable guest with bounded linear memory and an isolated source file.
var pdfCompilationCache = wazero.NewCompilationCache()

type pdfSource struct {
	file *os.File
	info fs.FileInfo
	font *pdfFontFS
}

func (s pdfSource) Open(name string) (fs.File, error) {
	if name == "." {
		return (embed.FS{}).Open(".")
	}
	if name != "input.pdf" {
		if s.font != nil {
			return s.font.Open(name)
		}
		return nil, fs.ErrNotExist
	}
	return pdfSourceHandle{io.NewSectionReader(s.file, 0, s.info.Size()), s.info}, nil
}

type pdfSourceHandle struct {
	*io.SectionReader
	info fs.FileInfo
}

func (h pdfSourceHandle) Stat() (fs.FileInfo, error) { return h.info, nil }
func (pdfSourceHandle) Close() error                 { return nil }

func renderPDFCover(ctx context.Context, f *os.File) ([]byte, error) {
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	// The PDFium WASM build uses 32-bit file offsets.
	if info.Size() > math.MaxUint32 {
		return nil, libraryindex.FailureTooLarge
	}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	pool, err := webassembly.Init(webassembly.Config{
		Context: ctx, MaxTotal: 1,
		RuntimeConfig: wazero.NewRuntimeConfig().WithCompilationCache(pdfCompilationCache).WithMemoryLimitPages(2048).WithCloseOnContextDone(true),
		FSConfig:      wazero.NewFSConfig().WithFSMount(pdfSource{f, info, installedPDFFont()}, "/"),
		Stdout:        io.Discard, Stderr: io.Discard,
	})
	if err != nil {
		return nil, pdfCoverError(ctx, err)
	}
	defer pool.Close()
	// First use compiles the bundled engine. Give every document its full
	// processing budget once that trusted, one-time compilation has finished.
	timeout := time.AfterFunc(12*time.Second, func() { cancel(context.DeadlineExceeded) })
	defer timeout.Stop()
	instance, err := pool.GetInstanceWithContext(ctx)
	if err != nil {
		return nil, pdfCoverError(ctx, err)
	}
	defer instance.Close()
	path := "/input.pdf"
	doc, err := instance.OpenDocument(&requests.OpenDocument{FilePath: &path})
	if err != nil {
		return nil, pdfCoverError(ctx, err)
	}
	defer instance.FPDF_CloseDocument(&requests.FPDF_CloseDocument{Document: doc.Document})
	security, err := instance.FPDF_GetSecurityHandlerRevision(&requests.FPDF_GetSecurityHandlerRevision{Document: doc.Document})
	if err != nil {
		return nil, pdfCoverError(ctx, err)
	}
	if security.SecurityHandlerRevision >= 0 {
		return nil, libraryindex.ErrNoCover
	}
	pages, err := instance.FPDF_GetPageCount(&requests.FPDF_GetPageCount{Document: doc.Document})
	if err != nil {
		return nil, pdfCoverError(ctx, err)
	}
	if pages.PageCount == 0 {
		return nil, libraryindex.ErrNoCover
	}
	page, err := instance.RenderPageInPixels(&requests.RenderPageInPixels{Page: requests.Page{ByIndex: &requests.PageByIndex{Document: doc.Document}}, Width: 256, Height: 256})
	if err != nil {
		return nil, pdfCoverError(ctx, err)
	}
	defer page.Cleanup()
	src := page.Result.RenderedImage
	if src == nil || src.Bounds().Empty() {
		return nil, libraryindex.ErrNoCover
	}
	canvas := image.NewRGBA(src.Bounds())
	draw.Draw(canvas, canvas.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	draw.Draw(canvas, canvas.Bounds(), src, src.Bounds().Min, draw.Over)
	var out bytes.Buffer
	if err := jpeg.Encode(&out, canvas, &jpeg.Options{Quality: 85}); err != nil {
		return nil, err
	}
	return out.Bytes(), context.Cause(ctx)
}

func pdfCoverError(ctx context.Context, err error) error {
	if cause := context.Cause(ctx); cause != nil {
		return cause
	}
	if errors.Is(err, pdferrors.ErrPassword) {
		return libraryindex.ErrNoCover
	}
	return errors.Join(libraryindex.FailureDecodeFailed, err)
}
