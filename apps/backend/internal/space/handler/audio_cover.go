package handler

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"os"
	"path/filepath"
	"strings"

	"taeu.kr/cohesion/internal/libraryindex"
)

// Bound the metadata inspected independently of the size of the audio samples.
const maxCoverMetadata = 16 << 20
const maxCoverRecords = 4096

func renderAudioCover(ctx context.Context, file *os.File) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	stat, err := file.Stat()
	if err != nil {
		return nil, err
	}
	source := io.NewSectionReader(file, 0, stat.Size())
	var picture io.ReadSeeker
	switch strings.ToLower(filepath.Ext(file.Name())) {
	case ".mp3", ".aac":
		picture, err = id3Cover(source)
	case ".flac":
		picture, err = flacCover(source)
	case ".m4a", ".m4b":
		picture, err = mp4Cover(source)
	case ".wav":
		picture, err = wavCover(source)
	case ".ogg", ".oga", ".opus":
		picture, err = oggCover(source)
	default:
		return nil, libraryindex.ErrNoCover
	}
	if err != nil {
		return nil, err
	}
	return renderCoverImage(ctx, picture)
}

type embeddedPictures struct{ other []byte }

// Front cover (3) wins over other pictures. Types 1 and 2 are file icons.
func (p *embeddedPictures) add(typ uint32, data []byte) bool {
	if len(data) == 0 || typ == 1 || typ == 2 {
		return false
	}
	if typ == 3 || p.other == nil {
		p.other = data
	}
	return typ == 3
}

func (p embeddedPictures) result() (io.ReadSeeker, error) {
	if len(p.other) == 0 {
		return nil, libraryindex.ErrNoCover
	}
	return bytes.NewReader(p.other), nil
}

func syncsafe32(data []byte) (uint32, bool) {
	var n uint32
	for _, b := range data {
		if b&0x80 != 0 {
			return 0, false
		}
		n = n<<7 | uint32(b)
	}
	return n, true
}

func undoUnsync(data []byte) []byte {
	n := 0
	for i := 0; i < len(data); i++ {
		data[n] = data[i]
		n++
		if data[i] == 0xff && i+1 < len(data) && data[i+1] == 0 {
			i++
		}
	}
	return data[:n]
}

func id3Cover(src *io.SectionReader) (io.ReadSeeker, error) {
	var head [10]byte
	if _, err := src.ReadAt(head[:], 0); err != nil || string(head[:3]) != "ID3" {
		return nil, libraryindex.ErrNoCover
	}
	end, valid := id3v2End(head[:])
	if !valid {
		return nil, libraryindex.FailureDecodeFailed
	}
	// The v2.4 footer is outside the size recorded in the header.
	size, _ := syncsafe32(head[6:10])
	if end > src.Size() {
		return nil, libraryindex.FailureDecodeFailed
	}
	if size > maxCoverMetadata {
		return nil, libraryindex.FailureTooLarge
	}
	data := make([]byte, size)
	if _, err := src.ReadAt(data, 10); err != nil {
		return nil, libraryindex.FailureDecodeFailed
	}
	major, flags := head[3], head[5]
	if major < 4 && flags&0x80 != 0 {
		data = undoUnsync(data)
	}
	if flags&0x40 != 0 {
		if major == 2 {
			return nil, libraryindex.ErrNoCover
		} // Compressed v2.2 tag.
		if len(data) < 4 {
			return nil, libraryindex.FailureDecodeFailed
		}
		length := int64(binary.BigEndian.Uint32(data)) + 4
		if major == 4 {
			s, ok := syncsafe32(data[:4])
			if !ok || s < 6 {
				return nil, libraryindex.FailureDecodeFailed
			}
			length = int64(s)
		}
		if length > int64(len(data)) {
			return nil, libraryindex.FailureDecodeFailed
		}
		data = data[length:]
	}
	var pictures embeddedPictures
	for count := 0; len(data) > 0 && data[0] != 0; count++ {
		if count >= maxCoverRecords {
			return nil, libraryindex.FailureTooLarge
		}
		headerSize := 10
		if major == 2 {
			headerSize = 6
		}
		if len(data) < headerSize {
			return nil, libraryindex.FailureDecodeFailed
		}
		var size uint32
		var picture bool
		var frameFlags byte
		if major == 2 {
			size = uint32(data[3])<<16 | uint32(data[4])<<8 | uint32(data[5])
			picture = string(data[:3]) == "PIC"
		} else {
			size = binary.BigEndian.Uint32(data[4:8])
			if major == 4 {
				var ok bool
				size, ok = syncsafe32(data[4:8])
				if !ok {
					return nil, libraryindex.FailureDecodeFailed
				}
			}
			frameFlags = data[9]
			picture = string(data[:4]) == "APIC"
		}
		if int64(size) > int64(len(data)-headerSize) {
			return nil, libraryindex.FailureDecodeFailed
		}
		frame := data[headerSize : headerSize+int(size)]
		data = data[headerSize+int(size):]
		if !picture {
			continue
		}
		if major == 3 && frameFlags&0xc0 != 0 || major == 4 && frameFlags&0x0c != 0 {
			continue
		} // Encrypted or compressed.
		if major == 4 && (flags&0x80 != 0 || frameFlags&2 != 0) {
			frame = undoUnsync(frame)
		}
		if (major == 3 && frameFlags&0x20 != 0 || major == 4 && frameFlags&0x40 != 0) && len(frame) > 0 {
			frame = frame[1:]
		}
		if major == 4 && frameFlags&1 != 0 {
			if len(frame) < 4 {
				return nil, libraryindex.FailureDecodeFailed
			}
			frame = frame[4:]
		}
		typ, body := id3Picture(frame, major)
		if pictures.add(typ, body) {
			break
		}
	}
	return pictures.result()
}

func id3Picture(frame []byte, major byte) (uint32, []byte) {
	if len(frame) < 5 {
		return 0, nil
	}
	encoding := frame[0]
	frame = frame[1:]
	if major == 2 {
		if string(frame[:3]) == "-->" {
			return 0, nil
		}
		frame = frame[3:]
	} else {
		mime, rest, ok := bytes.Cut(frame, []byte{0})
		if !ok || string(mime) == "-->" {
			return 0, nil
		}
		frame = rest
	}
	if len(frame) < 2 || encoding > 3 {
		return 0, nil
	}
	typ, desc := uint32(frame[0]), frame[1:]
	if encoding == 1 || encoding == 2 {
		for i := 0; i+1 < len(desc); i += 2 {
			if desc[i] == 0 && desc[i+1] == 0 {
				return typ, desc[i+2:]
			}
		}
	} else if i := bytes.IndexByte(desc, 0); i >= 0 {
		return typ, desc[i+1:]
	}
	return 0, nil
}

func mp4Cover(src *io.SectionReader) (io.ReadSeeker, error) {
	probe := mp4Probe{file: src, boxesLeft: maxCoverRecords}
	moov, ok := probe.findBox(mp4Box{end: src.Size()}, "moov")
	if !ok {
		return nil, libraryindex.ErrNoCover
	}
	meta, ok := probe.findBox(moov, "udta", "meta")
	if !ok {
		meta, ok = probe.findBox(moov, "meta")
	}
	if !ok || meta.end-meta.payload < 4 {
		return nil, libraryindex.ErrNoCover
	}
	meta.payload += 4 // FullBox version and flags.
	art, ok := probe.findBox(meta, "ilst", "covr", "data")
	if !ok || art.end-art.payload <= 8 {
		return nil, libraryindex.ErrNoCover
	}
	length := art.end - art.payload - 8
	if length > maxCoverMetadata {
		return nil, libraryindex.FailureTooLarge
	}
	return io.NewSectionReader(src, art.payload+8, length), nil
}

func wavCover(src *io.SectionReader) (io.ReadSeeker, error) {
	var h [12]byte
	if _, err := src.ReadAt(h[:], 0); err != nil || string(h[:4]) != "RIFF" || string(h[8:]) != "WAVE" {
		return nil, libraryindex.ErrNoCover
	}
	end := min(src.Size(), int64(binary.LittleEndian.Uint32(h[4:8]))+8)
	offset := int64(12)
	for n := 0; offset+8 <= end; n++ {
		if n >= maxCoverRecords {
			return nil, libraryindex.FailureTooLarge
		}
		if _, err := src.ReadAt(h[:8], offset); err != nil {
			return nil, libraryindex.FailureDecodeFailed
		}
		size := int64(binary.LittleEndian.Uint32(h[4:8]))
		offset += 8
		if size > end-offset {
			return nil, libraryindex.FailureDecodeFailed
		}
		if strings.EqualFold(string(h[:4]), "id3 ") {
			return id3Cover(io.NewSectionReader(src, offset, size))
		}
		offset += size + (size & 1)
	}
	return nil, libraryindex.ErrNoCover
}
