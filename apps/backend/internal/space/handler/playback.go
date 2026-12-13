package handler

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"taeu.kr/cohesion/internal/platform/web"
)

const segmentSeconds = 6
const segmentLimit = 16 << 20
const cacheLimit = 64 << 20

type playbackInfo struct {
	Kind          string  `json:"kind"`
	Duration      float64 `json:"duration"`
	OriginalMIME  string  `json:"originalMime"`
	Edge          int     `json:"edge"`
	Qualities     []int   `json:"qualities"`
	Revision      string  `json:"revision"`
	Compatible    string  `json:"compatible,omitempty"`
	cuts          []float64
	Width, Height int `json:"-"`
	source        os.FileInfo
}

type cachedPart struct {
	source os.FileInfo
	key    string
	data   []byte
}

type playbackService struct {
	toolGeneration atomic.Uint64
	generation     uint64
	init           sync.Once
	slot           chan struct{}
	encoder        string
	audioEncoder   bool
	ffmpeg         bool
	profiles       []playbackInfo
	parts          []cachedPart
	cachedBytes    int
}

type limitedOutput struct {
	buf   bytes.Buffer
	limit int
}

func (b *limitedOutput) Write(p []byte) (int, error) {
	if len(p) > b.limit-b.buf.Len() {
		return 0, fmt.Errorf("media output limit exceeded")
	}
	return b.buf.Write(p)
}

// Run media tools on an already-authorized, seekable descriptor. Demuxers cannot open other files or network URLs.
func mediaCommand(ctx context.Context, name string, file *os.File, limit int, args ...string) ([]byte, error) {
	path, err := resolveMediaTool(name)
	if err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, path, args...)
	if runtime.GOOS == "windows" {
		cmd.Dir = filepath.Dir(path)
	}
	if file != nil {
		cmd.Stdin = file
	}
	out := &limitedOutput{limit: limit}
	cmd.Stdout = out
	if err := cmd.Run(); err != nil {
		return nil, err
	}
	return out.buf.Bytes(), nil
}

func (s *playbackService) initialize() {
	s.encoder = ""
	s.ffmpeg = false
	s.audioEncoder = false
	s.profiles = nil
	s.parts = nil
	s.cachedBytes = 0
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	encoders, err := mediaCommand(ctx, "ffmpeg", nil, 256<<10, "-hide_banner", "-encoders")
	if err == nil {
		s.ffmpeg = true
		s.audioEncoder = strings.Contains(string(encoders), " aac ")
		for _, encoder := range []string{"libx264", "libopenh264"} {
			if strings.Contains(string(encoders), " "+encoder+" ") {
				s.encoder = encoder
				break
			}
		}
	}
}

const mediaFormats = "mov,matroska,webm,avi,mp3,wav,flac,ogg,aac,mpegts,mpeg,mpegvideo,asf,flv,mxf"

func inputArgs() []string {
	return []string{"-protocol_whitelist", "fd", "-format_whitelist", mediaFormats, "-i", "fd:"}
}

// The revision must survive metadata cache eviction during a long viewing session.
func mediaRevision(file *os.File, info os.FileInfo) string {
	digest := sha256.New()
	fmt.Fprintf(digest, "hls-v2\x00%s\x00%d/%d", file.Name(), info.Size(), info.ModTime().UnixNano())
	for _, offset := range []int64{0, max(0, info.Size()-4096)} {
		io.Copy(digest, io.NewSectionReader(file, offset, 4096))
	}
	return fmt.Sprintf("%x", digest.Sum(nil)[:16])
}

func (s *playbackService) inspect(ctx context.Context, file *os.File, info os.FileInfo) (playbackInfo, error) {
	for _, p := range s.profiles {
		if os.SameFile(info, p.source) && info.Size() == p.source.Size() && info.ModTime().Equal(p.source.ModTime()) {
			return p, nil
		}
	}
	args := []string{"-v", "error", "-show_entries", "format=format_name,duration,start_time:stream=codec_type,codec_name,width,height,pix_fmt,has_b_frames,channels,profile:stream_disposition=attached_pic", "-of", "json"}
	probeCtx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	raw, err := mediaCommand(probeCtx, "ffprobe", file, 128<<10, append(args, inputArgs()...)...)
	if err != nil {
		return playbackInfo{}, err
	}
	var probe struct {
		Format struct {
			Duration string
			Start    string `json:"start_time"`
			Name     string `json:"format_name"`
		}
		Streams []struct {
			Type          string `json:"codec_type"`
			Codec         string `json:"codec_name"`
			Width, Height int
			Pixel         string `json:"pix_fmt"`
			ReorderDepth  int    `json:"has_b_frames"`
			Channels      int
			Profile       string
			Disposition   struct {
				Cover int `json:"attached_pic"`
			}
		}
	}
	if err = json.Unmarshal(raw, &probe); err != nil {
		return playbackInfo{}, err
	}
	duration, err := strconv.ParseFloat(probe.Format.Duration, 64)
	if err != nil || math.IsNaN(duration) || duration <= 0 || duration > 7*86400 {
		return playbackInfo{}, fmt.Errorf("invalid duration")
	}
	p := playbackInfo{Duration: duration, Revision: mediaRevision(file, info), source: info, Qualities: []int{}}
	audio, video, pixel := "", "", ""
	copyAudio := true
	reorderDepth := 0
	for _, track := range probe.Streams {
		if track.Type == "audio" && audio == "" {
			audio = track.Codec
			copyAudio = audio == "aac" && track.Profile == "LC" && track.Channels > 0 && track.Channels <= 2
		}
		if track.Type == "video" && track.Disposition.Cover == 0 && video == "" {
			video = track.Codec
			pixel = track.Pixel
			reorderDepth = track.ReorderDepth
			p.Width = track.Width
			p.Height = track.Height
		}
	}
	format := strings.Split(probe.Format.Name, ",")[0]
	if video != "" {
		p.Kind = "video"
		p.Edge = min(p.Width, p.Height)
		if p.Edge < 2 || p.Width > 16384 || p.Height > 16384 || int64(p.Width)*int64(p.Height) > 40_000_000 {
			return playbackInfo{}, fmt.Errorf("invalid dimensions")
		}
		if format == "mov" && (audio == "" || audio == "aac") {
			switch video {
			case "h264":
				p.OriginalMIME = "video/mp4"
			case "hevc":
				p.OriginalMIME = "video/mp4; codecs=\"hvc1\""
			}
		}
		if format == "matroska" && (video == "vp8" || video == "vp9" || video == "av1") && (audio == "" || audio == "opus" || audio == "vorbis") && strings.HasSuffix(strings.ToLower(info.Name()), ".webm") {
			p.OriginalMIME = "video/webm"
			// AV1's MIME codec parameter needs profile, level and bit depth.
			if video != "av1" {
				codecs := video
				if audio != "" {
					codecs += "," + audio
				}
				p.OriginalMIME = fmt.Sprintf("video/webm; codecs=\"%s\"", codecs)
			}
		}
		// A copy rendition must start each segment at a real source keyframe.
		// Reordered frames require decoding across these per-request boundaries.
		if s.ffmpeg && video == "h264" && pixel == "yuv420p" && reorderDepth == 0 && p.OriginalMIME == "" && (copyAudio || s.audioEncoder) {
			start, _ := strconv.ParseFloat(probe.Format.Start, 64)
			if cuts := sourceSegmentCuts(ctx, file, start, duration); len(cuts) > 1 {
				p.cuts = cuts
				p.Compatible = "remux"
				if !copyAudio {
					p.Compatible = "audio"
				}
			}
		}
		if s.encoder != "" && (audio == "" || s.audioEncoder) {
			p.Qualities = append(p.Qualities, min(p.Edge, 2160))
			for _, edge := range []int{1080, 720, 480} {
				if edge < p.Qualities[0] {
					p.Qualities = append(p.Qualities, edge)
				}
			}
		}
	} else if audio != "" {
		p.Kind = "audio"
		if s.audioEncoder {
			p.Qualities = []int{0}
		}
		p.OriginalMIME = map[string]string{"flac": "audio/flac", "mp3": "audio/mpeg", "wav": "audio/wav", "ogg": "audio/ogg", "aac": "audio/aac", "mov": "audio/mp4"}[format]
	} else {
		return playbackInfo{}, fmt.Errorf("no media tracks")
	}
	if len(s.profiles) >= 128 {
		s.profiles = s.profiles[1:]
	}
	s.profiles = append(s.profiles, p)
	return p, nil
}

// Round a cut forward to the next AAC packet on the shared 48 kHz timeline.
func aacPadding(t float64) int64 {
	const frame = 1024
	return (frame - int64(math.Round(t*48000))%frame) % frame
}

func (s *playbackService) segment(ctx context.Context, file *os.File, p playbackInfo, quality, index int, start, duration float64) ([]byte, error) {
	key := fmt.Sprintf("%s/%d/%d", p.Revision, quality, index)
	for _, part := range s.parts {
		if part.key == key && os.SameFile(part.source, p.source) {
			return part.data, nil
		}
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	args := []string{"-v", "error", "-nostdin", "-threads", "2", "-ss", mediaTime(start)}
	args = append(args, inputArgs()...)
	copySource := quality == sourceQuality
	limit := duration
	if !copySource {
		// Read through the end of the last AAC packet instead of padding it
		// with silence. Video still ends at the playlist cut.
		limit += float64(aacPadding(start+duration)) / 48000
	}
	args = append(args, "-t", mediaTime(limit), "-sn", "-dn")
	if p.Kind == "video" {
		args = append(args, "-map", "0:V:0", "-map", "0:a:0?")
		if copySource {
			args = append(args, "-c:v", "copy")
		} else {
			// Use the short edge as the quality label for portrait and landscape alike.
			scale := fmt.Sprintf("scale=w='if(lt(iw,ih),%d,-2)':h='if(lt(iw,ih),-2,%d)',setsar=1", quality-quality%2, quality-quality%2)
			bitrate := min(12000, max(750, quality*quality/270))
			// Independent encodes must not reorder frames across the seek boundary.
			args = append(args, "-vf", "trim=end="+mediaTime(duration)+","+scale, "-c:v", s.encoder,
				"-bf", "0", "-fps_mode:v", "passthrough", "-enc_time_base:v", "1:90000",
				"-pix_fmt", "yuv420p", "-threads", "2", "-b:v", fmt.Sprintf("%dk", bitrate), "-maxrate", fmt.Sprintf("%dk", bitrate), "-bufsize", fmt.Sprintf("%dk", 2*bitrate))
		}
	} else {
		args = append(args, "-map", "0:a:0", "-vn")
	}
	if copySource && p.Compatible == "remux" {
		args = append(args, "-c:a", "copy")
	} else {
		// AAC packets span 1024 samples. Keep the global packet grid even on
		// random seeks and discard each encoder's single priming packet.
		filter := fmt.Sprintf("aresample=48000:first_pts=0,atrim=start_sample=%d:end_sample=%d",
			aacPadding(start), int64(math.Round(limit*48000)))
		args = append(args, "-af", filter, "-c:a", "aac", "-ac", "2", "-ar", "48000", "-b:a", "160k", "-bsf:a", "noise=drop=not(n)")
	}
	args = append(args, "-output_ts_offset", mediaTime(start), "-muxdelay", "0", "-f", "mpegts", "pipe:1")
	data, err := mediaCommand(ctx, "ffmpeg", file, segmentLimit, args...)
	if err != nil || len(data) == 0 {
		return nil, fmt.Errorf("could not encode segment")
	}
	for s.cachedBytes+len(data) > cacheLimit {
		s.cachedBytes -= len(s.parts[0].data)
		s.parts[0] = cachedPart{}
		s.parts = s.parts[1:]
	}
	s.parts = append(s.parts, cachedPart{source: p.source, key: key, data: data})
	s.cachedBytes += len(data)
	return data, nil
}

func (s *playbackService) serve(w http.ResponseWriter, r *http.Request, file *os.File, info os.FileInfo, mode string) *web.Error {
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'")
	s.init.Do(func() { s.slot = make(chan struct{}, 1); s.generation = s.toolGeneration.Load(); s.initialize() })
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	foregroundMedia.Add(1)
	select {
	case s.slot <- struct{}{}:
	case <-ctx.Done():
		foregroundMedia.Add(-1)
		return &web.Error{Code: 503, Message: "Media worker busy"}
	}
	// Release before serving bytes, so a slow client never occupies the worker.
	locked := true
	unlock := func() {
		if locked {
			<-s.slot
			foregroundMedia.Add(-1)
			locked = false
		}
	}
	defer unlock()
	if gen := s.toolGeneration.Load(); s.generation != gen {
		s.initialize()
		s.generation = gen
	}
	p, err := s.inspect(ctx, file, info)
	if err != nil {
		if _, lookup := resolveMediaTool("ffprobe"); lookup != nil {
			return &web.Error{Code: 503, Message: "Media tools unavailable"}
		}
		return &web.Error{Code: 415, Message: "Unsupported media"}
	}
	q := r.URL.Query()
	if mode == "info" {
		w.Header().Set("Content-Type", "application/json")
		if r.Method != "HEAD" {
			json.NewEncoder(w).Encode(p)
		}
		return nil
	}
	if q.Get("revision") != p.Revision {
		return &web.Error{Code: 409, Message: "Media changed; reopen the file"}
	}
	if mode == "original" && p.OriginalMIME != "" {
		unlock()
		w.Header().Set("Content-Type", strings.Split(p.OriginalMIME, ";")[0])
		http.ServeContent(w, r, info.Name(), time.Time{}, file)
		return nil
	}
	qualityName := q.Get("quality")
	quality, err := strconv.Atoi(qualityName)
	if qualityName == "source" && p.Compatible != "" {
		quality = sourceQuality
	} else if err != nil || !slices.Contains(p.Qualities, quality) {
		return &web.Error{Code: 400, Message: "Unavailable quality"}
	}
	count := int(math.Ceil(p.Duration / segmentSeconds))
	target := segmentSeconds
	if quality == sourceQuality {
		count = len(p.cuts) - 1
		for i := 0; i < count; i++ {
			target = max(target, int(math.Ceil(p.cuts[i+1]-p.cuts[i])))
		}
	}
	segmentBounds := func(index int) (float64, float64) {
		if quality == sourceQuality {
			return p.cuts[index], p.cuts[index+1] - p.cuts[index]
		}
		start := float64(index * segmentSeconds)
		return start, min(float64(segmentSeconds), p.Duration-start)
	}
	if mode == "playlist" {
		unlock()
		w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
		if r.Method == "HEAD" {
			return nil
		}
		fmt.Fprintf(w, "#EXTM3U\n#EXT-X-VERSION:3\n#EXT-X-TARGETDURATION:%d\n#EXT-X-PLAYLIST-TYPE:VOD\n#EXT-X-INDEPENDENT-SEGMENTS\n", target)
		if start, err := strconv.ParseFloat(q.Get("start"), 64); err == nil && start > 0 && start < p.Duration {
			fmt.Fprintf(w, "#EXT-X-START:TIME-OFFSET=%.3f,PRECISE=YES\n", start)
		}
		q = url.Values{"path": {q.Get("path")}, "stream": {"segment"}, "quality": {qualityName}, "revision": {p.Revision}}
		for i := 0; i < count; i++ {
			q.Set("part", strconv.Itoa(i))
			_, duration := segmentBounds(i)
			fmt.Fprintf(w, "#EXTINF:%.6f,\n?%s\n", duration, q.Encode())
		}
		io.WriteString(w, "#EXT-X-ENDLIST\n")
		return nil
	}
	index, err := strconv.Atoi(q.Get("part"))
	if mode != "segment" || err != nil || index < 0 || index >= count {
		return &web.Error{Code: 400, Message: "Invalid segment"}
	}
	start, duration := segmentBounds(index)
	data, err := s.segment(ctx, file, p, quality, index, start, duration)
	if err != nil {
		return &web.Error{Code: 503, Message: "Media conversion failed"}
	}
	unlock()
	w.Header().Set("Content-Type", "video/mp2t")
	http.ServeContent(w, r, "part.ts", time.Time{}, bytes.NewReader(data))
	return nil
}
