package handler

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

func TestFilePreviewPlayback(t *testing.T) {
	root := t.TempDir()
	_, mux := previewTestRoute(t, root)
	frame := make([]byte, 417) // MPEG-1 Layer III, 44.1 kHz at 128 kbps.
	copy(frame, []byte{0xff, 0xfb, 0x90, 0x64})
	id3 := append([]byte{'I', 'D', '3', 4, 0, 0x10, 0, 0, 0, 0}, []byte{'3', 'D', 'I', 4, 0, 0x10, 0, 0, 0, 0}...)
	wav := playbackTestWAV(1)
	for _, tc := range []struct {
		name, kind, mediaType string
		data                  []byte
	}{
		{"tagged.mp3", "audio", "audio/mpeg", append(id3, frame...)},
		{"padded.mp3", "audio", "audio/mpeg", bytes.Join([][]byte{id3, make([]byte, 4096), frame}, nil)},
		{"excessive-padding.mp3", "", "", bytes.Join([][]byte{id3, make([]byte, 4097), frame}, nil)},
		{"invalid-tag-revision.mp3", "", "", bytes.Join([][]byte{{'I', 'D', '3', 4, 0xff, 0, 0, 0, 0, 0}, frame}, nil)},
		{"invalid-tag-size.mp3", "", "", bytes.Join([][]byte{{'I', 'D', '3', 4, 0, 0, 0x80, 0, 0, 0}, frame}, nil)},
		{"extensionless", "audio", "audio/mpeg", frame},
		{"녹음 (PCM).wav", "audio", "audio/wav", wav},
		{"extensible.wav", "audio", "audio/wav", playbackTestWAV(0xfffe)},
		{"video.mp4", "video", "video/mp4", playbackTestMP4("avc1", 0x40)},
		{"silent.mp4", "video", "video/mp4", playbackTestMP4("avc3", 0)},
		{"truncated.mp3", "", "", frame[:len(frame)/2]},
		{"incomplete-frame.mp3", "", "", frame[:2]},
		{"tag-only.mp3", "", "", id3},
		{"compressed.wav", "", "", playbackTestWAV(7)},
		{"truncated.wav", "", "", wav[:len(wav)-2]},
		{"hevc.mp4", "", "", playbackTestMP4("hvc1", 0x40)},
		{"unknown-audio.mp4", "", "", playbackTestMP4("avc1", 0x69)},
		{"audio-only.mp4", "", "", playbackTestMP4("", 0x40)},
		{"fake.mp4", "", "", playbackTestBox("ftyp", []byte("isom\x00\x00\x00\x01"))},
		{"audio.html", "", "", wav},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := os.WriteFile(filepath.Join(root, tc.name), tc.data, 0600); err != nil {
				t.Fatal(err)
			}
			head := requestPreview(mux, http.MethodHead, tc.name)
			get := requestPreview(mux, http.MethodGet, tc.name)
			if tc.kind == "" {
				if head.Code != http.StatusUnsupportedMediaType || get.Code != head.Code || head.Header().Get("X-Cohesion-Preview-Kind") != "" {
					t.Fatalf("unsupported preview: HEAD %d, GET %d, headers %v", head.Code, get.Code, head.Header())
				}
				return
			}
			if head.Code != http.StatusOK || head.Body.Len() != 0 || get.Code != http.StatusOK || !bytes.Equal(get.Body.Bytes(), tc.data) {
				t.Fatalf("preview: HEAD %d (%d bytes), GET %d (%d bytes)", head.Code, head.Body.Len(), get.Code, get.Body.Len())
			}
			header := head.Header()
			if tc.kind == "video" && header.Get("X-Cohesion-Revision") == "" {
				t.Fatal("missing video revision")
			}
			if header.Get("X-Cohesion-Preview-Kind") != tc.kind || header.Get("Content-Type") != tc.mediaType ||
				header.Get("Content-Length") != fmt.Sprint(len(tc.data)) || header.Get("Accept-Ranges") != "bytes" ||
				header.Get("Cache-Control") != "private, no-store" || header.Get("X-Content-Type-Options") != "nosniff" ||
				header.Get("Cross-Origin-Resource-Policy") != "same-origin" || header.Get("Content-Security-Policy") == "" {
				t.Fatalf("preview headers: %v", header)
			}
			disposition, params, err := mime.ParseMediaType(header.Get("Content-Disposition"))
			if err != nil || disposition != "inline" || params["filename"] != tc.name {
				t.Fatalf("unexpected disposition: %s", header.Get("Content-Disposition"))
			}
			partial := requestPreviewRange(mux, http.MethodGet, tc.name, "bytes=-4")
			wantRange := fmt.Sprintf("bytes %d-%d/%d", len(tc.data)-4, len(tc.data)-1, len(tc.data))
			if partial.Code != http.StatusPartialContent || partial.Header().Get("Content-Range") != wantRange || !bytes.Equal(partial.Body.Bytes(), tc.data[len(tc.data)-4:]) {
				t.Fatalf("suffix range: status %d, headers %v, body %x", partial.Code, partial.Header(), partial.Body.Bytes())
			}
		})
	}
}

func TestFilePreviewID3Text(t *testing.T) {
	root := t.TempDir()
	_, mux := previewTestRoute(t, root)
	for _, contents := range []string{"ID3", "ID3 tags are used to store metadata.\n"} {
		if err := os.WriteFile(filepath.Join(root, "notes.txt"), []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
		response := requestPreview(mux, http.MethodGet, "notes.txt")
		if response.Code != http.StatusOK || response.Header().Get("Content-Type") != "text/plain; charset=utf-8" ||
			response.Header().Get("X-Cohesion-Preview-Kind") != "text" || response.Body.String() != contents {
			t.Fatalf("preview of %q returned %d, %v, %q", contents, response.Code, response.Header(), response.Body.String())
		}
	}
}

func TestFilePreviewLargeVideoWithMetadataAtEnd(t *testing.T) {
	root := t.TempDir()
	_, mux := previewTestRoute(t, root)
	file, err := os.Create(filepath.Join(root, "large.mp4"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { file.Close() })
	typeBox := playbackTestBox("ftyp", []byte("isom\x00\x00\x02\x00isommp41"))
	const dataSize = previewOriginalImageLimit + 16384
	var dataHeader [16]byte
	binary.BigEndian.PutUint32(dataHeader[:4], 1)
	copy(dataHeader[4:8], "mdat")
	binary.BigEndian.PutUint64(dataHeader[8:], dataSize+16)
	if _, err := file.Write(append(typeBox, dataHeader[:]...)); err != nil {
		t.Fatal(err)
	}
	sampleOffset := int64(len(typeBox)+len(dataHeader)) + dataSize/2
	if _, err := file.WriteAt([]byte("sample"), sampleOffset); err != nil {
		t.Fatal(err)
	}
	movie := playbackTestMovie("avc1", 0x40)
	movieOffset := int64(len(typeBox)+len(dataHeader)) + dataSize
	if _, err := file.WriteAt(movie, movieOffset); err != nil {
		t.Fatal(err)
	}
	size := movieOffset + int64(len(movie))
	probe := &countedPlaybackReader{File: file}
	if !supportsMP4(probe, size) || probe.bytesRead > 4096 {
		t.Fatalf("metadata probe read %d bytes", probe.bytesRead)
	}
	if head := requestPreview(mux, http.MethodHead, "large.mp4"); head.Code != http.StatusOK || head.Body.Len() != 0 || head.Header().Get("Content-Length") != fmt.Sprint(size) {
		t.Fatalf("large head: status %d, headers %v, length %d", head.Code, head.Header(), head.Body.Len())
	}
	partial := requestPreviewRange(mux, http.MethodGet, "large.mp4", fmt.Sprintf("bytes=%d-%d", sampleOffset, sampleOffset+5))
	wantRange := fmt.Sprintf("bytes %d-%d/%d", sampleOffset, sampleOffset+5, size)
	if partial.Code != http.StatusPartialContent || partial.Header().Get("Content-Range") != wantRange || partial.Body.String() != "sample" {
		t.Fatalf("video seek: status %d, headers %v, length %d", partial.Code, partial.Header(), partial.Body.Len())
	}
	invalid := requestPreviewRange(mux, http.MethodGet, "large.mp4", fmt.Sprintf("bytes=%d-", size))
	if invalid.Code != http.StatusRequestedRangeNotSatisfiable || invalid.Header().Get("Content-Range") != fmt.Sprintf("bytes */%d", size) {
		t.Fatalf("unsatisfiable range: status %d, headers %v", invalid.Code, invalid.Header())
	}
}

type countedPlaybackReader struct {
	*os.File
	bytesRead int
}

func (r *countedPlaybackReader) ReadAt(data []byte, offset int64) (int, error) {
	n, err := r.File.ReadAt(data, offset)
	r.bytesRead += n
	return n, err
}

func playbackTestWAV(formatTag uint16) []byte {
	format := []byte{0, 0, 1, 0, 0x40, 0x1f, 0, 0, 0x80, 0x3e, 0, 0, 2, 0, 16, 0}
	binary.LittleEndian.PutUint16(format[:2], formatTag)
	if formatTag == 0xfffe {
		format = append(format, 22, 0, 16, 0, 4, 0, 0, 0, 1, 0, 0, 0, 0, 0, 0x10, 0, 0x80, 0, 0, 0xaa, 0, 0x38, 0x9b, 0x71)
	}
	wav := []byte("RIFF\x00\x00\x00\x00WAVEJUNK\x01\x00\x00\x00\x00\x00fmt \x00\x00\x00\x00")
	binary.LittleEndian.PutUint32(wav[len(wav)-4:], uint32(len(format)))
	wav = append(wav, format...)
	wav = append(wav, []byte("data\x04\x00\x00\x00\x01\x02\x03\x04")...)
	binary.LittleEndian.PutUint32(wav[4:8], uint32(len(wav)-8))
	return wav
}

func playbackTestMP4(video string, audio byte) []byte {
	return bytes.Join([][]byte{
		playbackTestBox("ftyp", []byte("isom\x00\x00\x00\x01")),
		playbackTestMovie(video, audio),
		playbackTestBox("mdat", []byte("sample")),
	}, nil)
}

func playbackTestMovie(video string, audio byte) []byte {
	var tracks []byte
	if video != "" {
		avcC := playbackTestBox("avcC", []byte{1, 0x64, 0, 0x1f, 0xff, 0xe0, 0})
		tracks = append(tracks, playbackTestTrack("vide", playbackTestBox(video, append(make([]byte, 78), avcC...)))...)
	}
	if audio != 0 {
		const esDescriptor, decoderConfig, decoderSpecificInfo = 3, 4, 5
		esds := []byte{0, 0, 0, 0, esDescriptor, 22, 0, 1, 0, decoderConfig, 17, audio, 0x15, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, decoderSpecificInfo, 2, 0x12, 0x10}
		mp4a := playbackTestBox("mp4a", append(make([]byte, 28), playbackTestBox("esds", esds)...))
		tracks = append(tracks, playbackTestTrack("soun", mp4a)...)
	}
	return playbackTestBox("moov", tracks)
}

func playbackTestTrack(kind string, sample []byte) []byte {
	handler := playbackTestBox("hdlr", append(make([]byte, 8), kind...))
	description := playbackTestBox("stsd", append([]byte{0, 0, 0, 0, 0, 0, 0, 1}, sample...))
	media := append(handler, playbackTestBox("minf", playbackTestBox("stbl", description))...)
	return playbackTestBox("trak", playbackTestBox("mdia", media))
}

func playbackTestBox(kind string, payload []byte) []byte {
	box := make([]byte, len(payload)+8)
	binary.BigEndian.PutUint32(box[:4], uint32(len(box)))
	copy(box[4:8], kind)
	copy(box[8:], payload)
	return box
}
