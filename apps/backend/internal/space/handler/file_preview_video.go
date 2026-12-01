package handler

import (
	"encoding/binary"
	"io"
)

func looksLikeMP4(size int64, header []byte) bool {
	if len(header) < 8 {
		return false
	}
	length := int64(binary.BigEndian.Uint32(header[:4]))
	if length > size || (length > 1 && length < 8) {
		return false
	}
	switch string(header[4:8]) {
	case "ftyp", "moov", "mdat", "free", "skip", "wide":
		return true
	}
	return false
}

func supportsMP4(file io.ReaderAt, size int64) bool {
	// Only inspect box headers and small codec records. Seeking across mdat
	// handles both fast-start files and those with metadata after the samples.
	probe := mp4Probe{file: file, boxesLeft: 256}
	var hasType, hasVideo, hasData bool
	for offset := int64(0); offset < size; {
		box, ok := probe.nextBox(offset, size)
		if !ok {
			return false
		}
		switch box.kind {
		case "ftyp":
			hasType = box.end-box.payload >= 8
		case "moov":
			hasVideo = probe.supportsTracks(box)
			if !hasVideo {
				return false
			}
		case "mdat":
			hasData = hasData || box.end > box.payload
		}
		if hasType && hasVideo && hasData {
			return true
		}
		offset = box.end
	}
	return false
}

type mp4Box struct {
	kind    string
	payload int64
	end     int64
}

type mp4Probe struct {
	file      io.ReaderAt
	boxesLeft int
}

func (p *mp4Probe) nextBox(offset, end int64) (mp4Box, bool) {
	var header [8]byte
	available := end - offset
	headerSize := int64(len(header))
	if p.boxesLeft == 0 || available < headerSize {
		return mp4Box{}, false
	}
	p.boxesLeft--
	if _, err := p.file.ReadAt(header[:], offset); err != nil {
		return mp4Box{}, false
	}
	kind := string(header[4:])
	length := uint64(binary.BigEndian.Uint32(header[:4]))
	switch length {
	case 0:
		length = uint64(available)
	case 1:
		if available < 16 {
			return mp4Box{}, false
		}
		if _, err := p.file.ReadAt(header[:], offset+headerSize); err != nil {
			return mp4Box{}, false
		}
		headerSize += int64(len(header))
		length = binary.BigEndian.Uint64(header[:])
	}
	if length < uint64(headerSize) || length > uint64(available) {
		return mp4Box{}, false
	}
	return mp4Box{kind, offset + headerSize, offset + int64(length)}, true
}

func (p *mp4Probe) findBox(parent mp4Box, kinds ...string) (mp4Box, bool) {
	for _, kind := range kinds {
		var found bool
		for offset := parent.payload; offset < parent.end; {
			box, ok := p.nextBox(offset, parent.end)
			if !ok {
				return mp4Box{}, false
			}
			if box.kind == kind {
				parent = box
				found = true
				break
			}
			offset = box.end
		}
		if !found {
			return mp4Box{}, false
		}
	}
	return parent, true
}

func (p *mp4Probe) supportsTracks(movie mp4Box) bool {
	var hasVideo bool
	for offset := movie.payload; offset < movie.end; {
		track, ok := p.nextBox(offset, movie.end)
		if !ok {
			return false
		}
		offset = track.end
		if track.kind != "trak" {
			continue
		}
		media, ok := p.findBox(track, "mdia")
		if !ok {
			return false
		}
		handler, ok := p.findBox(media, "hdlr")
		var handlerType [4]byte
		if !ok || handler.end-handler.payload < 12 {
			return false
		}
		if _, err := p.file.ReadAt(handlerType[:], handler.payload+8); err != nil {
			return false
		}
		kind := string(handlerType[:])
		if kind == "vide" || kind == "soun" {
			if !p.supportsSamples(media, kind) {
				return false
			}
			hasVideo = hasVideo || kind == "vide"
		}
	}
	return hasVideo
}

func (p *mp4Probe) supportsSamples(media mp4Box, kind string) bool {
	descriptions, ok := p.findBox(media, "minf", "stbl", "stsd")
	if !ok || descriptions.end-descriptions.payload < 8 {
		return false
	}
	var entries [4]byte
	if _, err := p.file.ReadAt(entries[:], descriptions.payload+4); err != nil {
		return false
	}
	count := binary.BigEndian.Uint32(entries[:])
	if count == 0 || count > uint32(p.boxesLeft) {
		return false
	}
	offset := descriptions.payload + 8
	for range count {
		entry, ok := p.nextBox(offset, descriptions.end)
		if !ok {
			return false
		}
		offset = entry.end
		if kind == "vide" {
			if !p.supportsAVC(entry) {
				return false
			}
		} else if !p.supportsAAC(entry) {
			return false
		}
	}
	return offset == descriptions.end
}

func (p *mp4Probe) supportsAVC(entry mp4Box) bool {
	if (entry.kind != "avc1" && entry.kind != "avc3") || entry.end-entry.payload < 78 {
		return false
	}
	entry.payload += 78 // Fixed VisualSampleEntry fields before child boxes.
	config, ok := p.findBox(entry, "avcC")
	var version [1]byte
	if !ok || config.end-config.payload < 7 {
		return false
	}
	_, err := p.file.ReadAt(version[:], config.payload)
	return err == nil && version[0] == 1
}

func (p *mp4Probe) supportsAAC(entry mp4Box) bool {
	if entry.kind != "mp4a" || entry.end-entry.payload < 28 {
		return false
	}
	entry.payload += 28 // Fixed AudioSampleEntry fields before child boxes.
	config, ok := p.findBox(entry, "esds")
	var data [256]byte
	length := config.end - config.payload
	if !ok || length < 4 || length > int64(len(data)) {
		return false
	}
	if _, err := p.file.ReadAt(data[:length], config.payload); err != nil {
		return false
	}
	stream := mp4Descriptor(data[4:length], 3)
	if len(stream) < 3 {
		return false
	}
	// Skip optional dependency, URL, and clock fields in the stream descriptor.
	offset := 3
	if stream[2]&0x80 != 0 {
		offset += 2
	}
	if stream[2]&0x40 != 0 {
		if offset >= len(stream) {
			return false
		}
		offset += 1 + int(stream[offset])
	}
	if stream[2]&0x20 != 0 {
		offset += 2
	}
	if offset >= len(stream) {
		return false
	}
	decoder := mp4Descriptor(stream[offset:], 4)
	if len(decoder) < 13 || (decoder[0] != 0x40 && (decoder[0] < 0x66 || decoder[0] > 0x68)) {
		return false
	}
	// mp4a can describe several codecs. Check the AAC audio object type as
	// well as the MPEG-4 Audio / MPEG-2 AAC decoder identifier.
	audio := mp4Descriptor(decoder[13:], 5)
	if len(audio) < 2 {
		return false
	}
	objectType := int(audio[0] >> 3)
	if objectType == 31 {
		objectType = 32 + (int(audio[0]&7)<<3 | int(audio[1]>>5))
	}
	switch objectType {
	case 1, 2, 3, 4, 5, 6, 17, 19, 20, 23, 29, 39, 42:
		return true
	}
	return false
}

func mp4Descriptor(data []byte, tag byte) []byte {
	if len(data) == 0 || data[0] != tag {
		return nil
	}
	length := 0
	for i := 1; i < min(len(data), 5); i++ {
		length = length<<7 | int(data[i]&0x7f)
		if data[i]&0x80 == 0 {
			start := i + 1
			if length <= len(data)-start {
				return data[start : start+length]
			}
			break
		}
	}
	return nil
}
