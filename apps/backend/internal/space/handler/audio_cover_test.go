package handler

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"taeu.kr/cohesion/internal/libraryindex"
)

func coverTestPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 50, 75))
	for y := 0; y < 75; y++ {
		for x := 0; x < 50; x++ {
			img.Set(x, y, color.RGBA{R: 192, G: 20, B: 32, A: 255})
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}
func verifyAudioCover(t *testing.T, path string) {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	data, err := renderAudioCover(t.Context(), f)
	if err != nil {
		t.Fatal(err)
	}
	img, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if img.Bounds().Dx() != 50 || img.Bounds().Dy() != 75 {
		t.Fatal(img.Bounds())
	}
	r, g, _, _ := img.At(25, 35).RGBA()
	if r < 40000 || g > 10000 {
		t.Fatal("incorrect cover color")
	}
}

func testFLACPicture(body []byte) []byte {
	var b bytes.Buffer
	write := func(n uint32) { binary.Write(&b, binary.BigEndian, n) }
	write(3)
	write(9)
	b.WriteString("image/png")
	write(0)
	write(50)
	write(75)
	write(24)
	write(0)
	write(uint32(len(body)))
	b.Write(body)
	return b.Bytes()
}

func TestAudioAttachedArtwork(t *testing.T) {
	// FFmpeg authors actual music containers; the product itself needs no executable.
	ffmpeg, err := resolveMediaTool("ffmpeg")
	if err != nil {
		t.Skip("test fixture generation requires FFmpeg")
	}
	dir := t.TempDir()
	img := coverTestPNG(t)
	path := filepath.Join(dir, "front.png")
	if err := os.WriteFile(path, img, 0600); err != nil {
		t.Fatal(err)
	}
	for _, ext := range []string{"mp3", "flac", "m4a", "ogg", "opus"} {
		t.Run(ext, func(t *testing.T) {
			out := filepath.Join(dir, "album."+ext)
			args := []string{"-v", "error", "-f", "lavfi", "-i", "anullsrc=r=48000:cl=stereo:d=0.1"}
			if ext == "ogg" || ext == "opus" {
				args = append(args, "-metadata", "METADATA_BLOCK_PICTURE="+base64.StdEncoding.EncodeToString(testFLACPicture(img)))
				if ext == "ogg" {
					args = append(args, "-c:a", "vorbis", "-strict", "experimental")
				}
			} else {
				args = append(args, "-i", path, "-map", "0:a", "-map", "1:v", "-c:v", "copy", "-disposition:v:0", "attached_pic", "-metadata:s:v:0", "comment=Cover (front)")
			}
			if data, err := exec.Command(ffmpeg, append(args, out)...).CombinedOutput(); err != nil {
				t.Fatalf("generate: %v %s", err, data)
			}
			verifyAudioCover(t, out)
		})
	}
}

func TestAudioCoverLimitsAndMissing(t *testing.T) {
	src := func(b []byte) *io.SectionReader { return io.NewSectionReader(bytes.NewReader(b), 0, int64(len(b))) }
	// Simulate a large file with an oversized ID3 header. The body should never be read.
	header := bytes.NewReader([]byte{'I', 'D', '3', 4, 0, 0, 127, 127, 127, 127})
	if _, err := id3Cover(io.NewSectionReader(header, 0, 1<<29)); !errors.Is(err, libraryindex.FailureTooLarge) {
		t.Fatal(err)
	}
	if _, err := flacCover(src([]byte("fLaC\x80\x00\x00\x00"))); !errors.Is(err, libraryindex.ErrNoCover) {
		t.Fatal(err)
	}
	if _, err := flacCover(src([]byte("fLaC\x86\xff\xff\xff"))); !errors.Is(err, libraryindex.FailureDecodeFailed) {
		t.Fatal(err)
	}
	if _, err := mp4Cover(src([]byte("\x00\x00\x00\x08ftyp"))); !errors.Is(err, libraryindex.ErrNoCover) {
		t.Fatal(err)
	}
	if _, _, err := readFLACPicture([]byte{0, 0, 0, 3, 0xff, 0xff, 0xff, 0xff}); !errors.Is(err, libraryindex.FailureDecodeFailed) {
		t.Fatal(err)
	}
	// URL picture types never resolve on the network or local filesystem.
	if _, data, err := readFLACPicture([]byte("\x00\x00\x00\x03\x00\x00\x00\x03-->untrusted")); err != nil || data != nil {
		t.Fatal(data, err)
	}
}

func TestWAVEmbeddedID3AndFrontPreference(t *testing.T) {
	pngBytes := coverTestPNG(t)
	syncsafe := func(n int) []byte {
		return []byte{byte(n>>21) & 127, byte(n>>14) & 127, byte(n>>7) & 127, byte(n) & 127}
	}
	frame := func(typ byte, body []byte) []byte {
		payload := append([]byte("\x00image/png\x00"), typ, 0)
		payload = append(payload, body...)
		f := append([]byte("APIC"), syncsafe(len(payload))...)
		f = append(f, 0, 0)
		return append(f, payload...)
	}
	frames := append(frame(4, []byte("ignored back")), frame(3, pngBytes)...)
	tag := append([]byte("ID3\x04\x00\x00"), syncsafe(len(frames))...)
	tag = append(tag, frames...)
	var wav bytes.Buffer
	wav.WriteString("RIFF")
	binary.Write(&wav, binary.LittleEndian, uint32(12+len(tag)+len(tag)%2))
	wav.WriteString("WAVEid3 ")
	binary.Write(&wav, binary.LittleEndian, uint32(len(tag)))
	wav.Write(tag)
	if len(tag)%2 != 0 {
		wav.WriteByte(0)
	}
	p := filepath.Join(t.TempDir(), "song.wav")
	if err := os.WriteFile(p, wav.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	verifyAudioCover(t, p)
}
