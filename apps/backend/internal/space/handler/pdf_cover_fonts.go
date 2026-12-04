package handler

import (
	"embed"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
)

// PDFium searches this guest directory for a substitute when a PDF omits its
// Korean font. Only the selected file is visible in the synthetic directory.
func installedPDFFont() *pdfFontFS {
	var paths []string
	switch runtime.GOOS {
	case "windows":
		if root := os.Getenv("SystemRoot"); filepath.IsAbs(root) {
			paths = []string{filepath.Join(root, "Fonts", "malgun.ttf")}
		}
	case "darwin":
		paths = []string{"/System/Library/Fonts/AppleSDGothicNeo.ttc"}
	case "linux":
		paths = []string{
			"/usr/share/fonts/opentype/noto/NotoSansCJK-Regular.ttc",
			"/usr/share/fonts/google-noto-sans-cjk-ttc/NotoSansCJK-Regular.ttc",
			"/usr/share/fonts/noto-cjk/NotoSansCJK-Regular.ttc",
			"/usr/share/fonts/truetype/nanum/NanumGothic.ttf",
		}
	}
	for _, path := range paths {
		info, err := os.Lstat(path)
		if err == nil && info.Mode().IsRegular() {
			return &pdfFontFS{path, info}
		}
	}
	return nil
}

type pdfFontFS struct {
	path string
	info fs.FileInfo
}

func (s pdfFontFS) Open(name string) (fs.File, error) {
	switch name {
	case "usr", "usr/share":
		return (embed.FS{}).Open(".")
	case "usr/share/fonts":
		root, err := (embed.FS{}).Open(".")
		if err != nil {
			return nil, err
		}
		return &pdfFontDir{File: root, entry: fs.FileInfoToDirEntry(s.info)}, nil
	case "usr/share/fonts/" + s.info.Name():
		f, err := os.Open(s.path)
		if err != nil {
			return nil, err
		}
		info, err := f.Stat()
		if err != nil || !os.SameFile(s.info, info) {
			f.Close()
			return nil, fs.ErrNotExist
		}
		return f, nil
	default:
		return nil, fs.ErrNotExist
	}
}

type pdfFontDir struct {
	fs.File
	entry fs.DirEntry
}

func (d *pdfFontDir) ReadDir(n int) ([]fs.DirEntry, error) {
	if d.entry == nil {
		if n > 0 {
			return nil, io.EOF
		}
		return nil, nil
	}
	items := []fs.DirEntry{d.entry}
	d.entry = nil
	return items, nil
}
