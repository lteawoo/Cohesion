package handler

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"io"

	"taeu.kr/cohesion/internal/libraryindex"
)

// Both FLAC PICTURE blocks and Vorbis/Opus METADATA_BLOCK_PICTURE comments use
// the same big-endian layout (RFC 9639 section 8.8).
func readFLACPicture(data []byte) (uint32, []byte, error) {
	if len(data) < 4 {
		return 0, nil, libraryindex.FailureDecodeFailed
	}
	typ := binary.BigEndian.Uint32(data)
	mime, rest, ok := coverField(data[4:], binary.BigEndian)
	if !ok {
		return 0, nil, libraryindex.FailureDecodeFailed
	}
	if string(mime) == "-->" {
		return typ, nil, nil
	}
	_, rest, ok = coverField(rest, binary.BigEndian)
	if !ok || len(rest) < 16 {
		return 0, nil, libraryindex.FailureDecodeFailed
	}
	body, _, ok := coverField(rest[16:], binary.BigEndian)
	if !ok {
		return 0, nil, libraryindex.FailureDecodeFailed
	}
	return typ, body, nil
}

func coverField(data []byte, order binary.ByteOrder) (field, remaining []byte, ok bool) {
	if len(data) < 4 {
		return nil, nil, false
	}
	size := int64(order.Uint32(data))
	if size > int64(len(data)-4) {
		return nil, nil, false
	}
	return data[4 : 4+size], data[4+size:], true
}

func flacCover(src *io.SectionReader) (io.ReadSeeker, error) {
	var h [4]byte
	if _, err := src.ReadAt(h[:], 0); err != nil || string(h[:]) != "fLaC" {
		return nil, libraryindex.ErrNoCover
	}
	var pictures embeddedPictures
	var allocated int64
	offset := int64(4)
	for n := 0; n < maxCoverRecords; n++ {
		if _, err := src.ReadAt(h[:], offset); err != nil {
			return nil, libraryindex.FailureDecodeFailed
		}
		offset += 4
		size := int64(h[1])<<16 | int64(h[2])<<8 | int64(h[3])
		if size > src.Size()-offset {
			return nil, libraryindex.FailureDecodeFailed
		}
		if h[0]&0x7f == 6 {
			allocated += size
			if allocated > maxCoverMetadata {
				return nil, libraryindex.FailureTooLarge
			}
			data := make([]byte, size)
			if _, err := src.ReadAt(data, offset); err != nil {
				return nil, libraryindex.FailureDecodeFailed
			}
			typ, body, err := readFLACPicture(data)
			if err != nil {
				return nil, err
			}
			if pictures.add(typ, body) {
				return pictures.result()
			}
		}
		if h[0]&0x80 != 0 {
			return pictures.result()
		}
		offset += size
	}
	return nil, libraryindex.FailureTooLarge
}

func vorbisPictures(data []byte) (io.ReadSeeker, error) {
	_, rest, ok := coverField(data, binary.LittleEndian)
	if !ok || len(rest) < 4 {
		return nil, libraryindex.FailureDecodeFailed
	}
	n := binary.LittleEndian.Uint32(rest)
	if n > maxCoverRecords {
		return nil, libraryindex.FailureTooLarge
	}
	rest = rest[4:]
	var pictures embeddedPictures
	for range n {
		field, next, ok := coverField(rest, binary.LittleEndian)
		if !ok {
			return nil, libraryindex.FailureDecodeFailed
		}
		rest = next
		key, value, ok := bytes.Cut(field, []byte("="))
		if !ok || !bytes.EqualFold(key, []byte("METADATA_BLOCK_PICTURE")) {
			continue
		}
		raw := make([]byte, base64.StdEncoding.DecodedLen(len(value)))
		count, err := base64.StdEncoding.Decode(raw, value)
		if err != nil {
			return nil, libraryindex.FailureDecodeFailed
		}
		typ, body, err := readFLACPicture(raw[:count])
		if err != nil {
			return nil, err
		}
		if pictures.add(typ, body) {
			break
		}
	}
	return pictures.result()
}

func oggCover(src *io.SectionReader) (io.ReadSeeker, error) {
	// Vorbis and Opus store comments in their second packet. It may span many
	// pages; skip interleaved streams and never scan the audio packets.
	var packet bytes.Buffer
	var serial uint32
	var tags []byte
	var offset int64
	for page := 0; page < maxCoverRecords; page++ {
		var h [27]byte
		if _, err := src.ReadAt(h[:], offset); err != nil || string(h[:4]) != "OggS" || h[4] != 0 {
			return nil, libraryindex.ErrNoCover
		}
		offset += int64(len(h))
		pageSerial := binary.LittleEndian.Uint32(h[14:])
		if page == 0 {
			serial = pageSerial
		}
		laces := make([]byte, int(h[26]))
		if _, err := src.ReadAt(laces, offset); err != nil {
			return nil, libraryindex.FailureDecodeFailed
		}
		offset += int64(len(laces))
		length := 0
		for _, lace := range laces {
			length += int(lace)
		}
		end := offset + int64(length)
		if end > src.Size() {
			return nil, libraryindex.FailureDecodeFailed
		}
		if end > maxCoverMetadata {
			return nil, libraryindex.FailureTooLarge
		}
		if serial != pageSerial {
			offset = end
			continue
		}
		payload := make([]byte, length)
		if _, err := src.ReadAt(payload, offset); err != nil {
			return nil, libraryindex.FailureDecodeFailed
		}
		offset = end
		for _, lace := range laces {
			packet.Write(payload[:lace])
			payload = payload[lace:]
			if lace == 255 {
				continue
			}
			data := packet.Bytes()
			if tags != nil {
				if !bytes.HasPrefix(data, tags) {
					return nil, libraryindex.ErrNoCover
				}
				return vorbisPictures(data[len(tags):])
			}
			switch {
			case bytes.HasPrefix(data, []byte("OpusHead")):
				tags = []byte("OpusTags")
			case bytes.HasPrefix(data, []byte("\x01vorbis")):
				tags = []byte("\x03vorbis")
			default:
				return nil, libraryindex.ErrNoCover
			}
			packet.Reset()
		}
	}
	return nil, libraryindex.FailureTooLarge
}
