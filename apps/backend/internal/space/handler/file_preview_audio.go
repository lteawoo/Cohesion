package handler

import (
	"encoding/binary"
	"io"
)

// detectPlayback only reads container and codec metadata. A non-empty kind with
// an empty MIME type means the file resembles media but is outside preview support.
func detectPlayback(file io.ReaderAt, size int64, header []byte) (kind, mediaType string) {
	offset, tagged := id3v2End(header)
	switch {
	case tagged:
		if supportsMP3(file, size, offset, 4096) {
			return "audio", "audio/mpeg"
		}
		return "audio", ""
	case len(header) >= 4 && mp3FrameLength([4]byte(header[:4])) > 0:
		if supportsMP3(file, size, 0, 0) {
			return "audio", "audio/mpeg"
		}
		return "audio", ""
	case len(header) >= 12 && string(header[:4]) == "RIFF" && string(header[8:12]) == "WAVE":
		if supportsWAV(file, size, header) {
			return "audio", "audio/wav"
		}
		return "audio", ""
	case looksLikeMP4(size, header):
		if supportsMP4(file, size) {
			return "video", "video/mp4"
		}
		return "video", ""
	default:
		return "", ""
	}
}

func id3v2End(header []byte) (int64, bool) {
	if len(header) < 10 || string(header[:3]) != "ID3" || header[3] < 2 || header[3] > 4 || header[4] == 0xff {
		return 0, false
	}
	// The tag size uses seven bits per byte. Skip embedded album artwork
	// without reading it into memory.
	var offset int64
	for _, b := range header[6:10] {
		if b&0x80 != 0 {
			return 0, false
		}
		offset = offset<<7 | int64(b)
	}
	offset += 10
	if header[3] == 4 && header[5]&0x10 != 0 {
		offset += 10
	}
	return offset, true
}

func supportsMP3(file io.ReaderAt, size, offset int64, padding int) bool {
	if size-offset < 4 {
		return false
	}
	data := make([]byte, min(size-offset, int64(padding+4)))
	if _, err := file.ReadAt(data, offset); err != nil {
		return false
	}
	for i := 0; i <= padding && i+4 <= len(data); i++ {
		if data[i] != 0 {
			length := mp3FrameLength([4]byte(data[i : i+4]))
			return length > 0 && length <= size-offset-int64(i)
		}
	}
	return false
}

func mp3FrameLength(frame [4]byte) int64 {
	version := (frame[1] >> 3) & 3
	bitrate := frame[2] >> 4
	sampleRate := (frame[2] >> 2) & 3
	if frame[0] != 0xff || frame[1]&0xe6 != 0xe2 || version == 1 || bitrate == 0 || bitrate == 15 || sampleRate == 3 {
		return 0
	}
	hz := [3]int64{44100, 48000, 32000}[sampleRate]
	padding := int64((frame[2] >> 1) & 1)
	if version == 3 {
		kbps := [14]int64{32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320}[bitrate-1]
		return 144000*kbps/hz + padding
	}
	if version == 2 {
		hz /= 2
	} else {
		hz /= 4
	}
	kbps := [14]int64{8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160}[bitrate-1]
	return 72000*kbps/hz + padding
}

func supportsWAV(file io.ReaderAt, size int64, header []byte) bool {
	end := int64(binary.LittleEndian.Uint32(header[4:8])) + 8
	if end > size {
		return false
	}
	var blockSize int64
	for offset, chunks := int64(12), 0; end-offset >= 8 && chunks < 128; chunks++ {
		var chunk [8]byte
		if _, err := file.ReadAt(chunk[:], offset); err != nil {
			return false
		}
		length := int64(binary.LittleEndian.Uint32(chunk[4:]))
		payload := offset + 8
		if length > end-payload {
			return false
		}
		switch string(chunk[:4]) {
		case "fmt ":
			blockSize = pcmBlockSize(file, payload, length)
			if blockSize == 0 {
				return false
			}
		case "data":
			return blockSize > 0 && length > 0 && length%blockSize == 0
		}
		offset = payload + length + length%2 // RIFF chunks are word-aligned.
	}
	return false
}

func pcmBlockSize(file io.ReaderAt, offset, size int64) int64 {
	var format [40]byte
	if size < 16 {
		return 0
	}
	if _, err := file.ReadAt(format[:min(size, int64(len(format)))], offset); err != nil {
		return 0
	}
	order := binary.LittleEndian
	switch order.Uint16(format[:2]) {
	case 1: // WAVE_FORMAT_PCM
	case 0xfffe: // WAVE_FORMAT_EXTENSIBLE with the integer PCM subtype.
		pcm := [16]byte{1, 0, 0, 0, 0, 0, 0x10, 0, 0x80, 0, 0, 0xaa, 0, 0x38, 0x9b, 0x71}
		if size < 40 || order.Uint16(format[16:18]) < 22 || [16]byte(format[24:]) != pcm {
			return 0
		}
	default:
		return 0
	}
	channels := int64(order.Uint16(format[2:4]))
	rate := order.Uint32(format[4:8])
	alignment := int64(order.Uint16(format[12:14]))
	bits := int64(order.Uint16(format[14:16]))
	if rate == 0 || channels == 0 || bits < 8 || bits > 32 || bits%8 != 0 || alignment != channels*(bits/8) {
		return 0
	}
	return alignment
}
