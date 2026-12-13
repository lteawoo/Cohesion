package handler

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestTranscodedTimeline(t *testing.T) {
	var s playbackService
	s.initialize()
	probe, err := resolveMediaTool("ffprobe")
	if err != nil || s.encoder == "" || !s.audioEncoder {
		t.Skip("requires ffprobe and FFmpeg with H.264 and AAC")
	}
	ffmpeg, err := resolveMediaTool("ffmpeg")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "sample.mkv")
	cmd := exec.CommandContext(t.Context(), ffmpeg, "-v", "error",
		"-f", "lavfi", "-i", "testsrc2=size=320x180:rate=24000/1001",
		"-f", "lavfi", "-i", "sine=sample_rate=48000",
		"-t", "13", "-c:v", s.encoder, "-b:v", "400k", "-c:a", "flac", path)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("fixture: %v %s", err, out)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		t.Fatal(err)
	}
	p := playbackInfo{Kind: "video", source: info, Duration: 13}
	// Seek first. Segment timing must not depend on the previous request.
	var parts [3][]byte
	for _, i := range []int{1, 0, 2} {
		start := float64(i * segmentSeconds)
		parts[i], err = s.segment(t.Context(), f, p, 180, i, start, min(segmentSeconds, p.Duration-start))
		if err != nil {
			t.Fatal(err)
		}
	}
	last := map[string]int64{}
	for i, data := range parts {
		ts := filepath.Join(t.TempDir(), "part.ts")
		if err := os.WriteFile(ts, data, 0600); err != nil {
			t.Fatal(err)
		}
		raw, err := exec.CommandContext(t.Context(), probe, "-v", "error", "-show_entries", "packet=codec_type,dts", "-of", "json", ts).Output()
		if err != nil {
			t.Fatal(err)
		}
		var result struct {
			Packets []struct {
				Kind string `json:"codec_type"`
				DTS  int64
			}
		}
		if err := json.Unmarshal(raw, &result); err != nil {
			t.Fatal(err)
		}
		seen := map[string]bool{}
		for _, pkt := range result.Packets {
			k := pkt.Kind
			const aacTicks = 1024 * 90000 / 48000
			if prev, ok := last[k]; ok && (pkt.DTS <= prev || (k == "audio" && pkt.DTS-prev != aacTicks) || (k == "video" && pkt.DTS-prev > 4500)) {
				t.Errorf("part %d %s DTS %d after %d", i, k, pkt.DTS, prev)
			}
			seen[k] = true
			last[k] = pkt.DTS
		}
		if !seen["video"] || !seen["audio"] {
			t.Fatalf("part %d missing tracks: %v", i, seen)
		}
	}
}
