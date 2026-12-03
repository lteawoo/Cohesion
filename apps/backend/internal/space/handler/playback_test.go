package handler

import (
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestPlaybackQualityAndSegmentBounds(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "fixture")
	if err := os.WriteFile(path, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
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
	var s playbackService
	s.init.Do(func() { s.slot = make(chan struct{}, 1) })
	s.profiles = []playbackInfo{{Kind: "video", Duration: 13.5, Edge: 720, Qualities: []int{720, 480}, Revision: "known", source: info}}
	for _, test := range []struct {
		mode, revision        string
		quality, part, status int
	}{
		{"playlist", "known", 480, 0, 200}, {"playlist", "changed", 480, 0, 409}, {"playlist", "known", 1080, 0, 400}, {"segment", "known", 480, 3, 400},
	} {
		req := httptest.NewRequest("GET", fmt.Sprintf("/preview?revision=%s&quality=%d&part=%d&path=test", test.revision, test.quality, test.part), nil)
		rec := httptest.NewRecorder()
		failure := s.serve(rec, req, f, info, test.mode)
		if test.status != 200 {
			if failure == nil || failure.Code != test.status {
				t.Fatalf("%+v: %v", test, failure)
			}
			continue
		}
		if failure != nil || strings.Count(rec.Body.String(), "#EXTINF:") != 3 || !strings.Contains(rec.Body.String(), "#EXTINF:1.500000,") {
			t.Fatalf("playlist: %v %s", failure, rec.Body)
		}
	}
}

func TestMediaOutputBound(t *testing.T) {
	w := limitedOutput{limit: 2}
	if _, err := w.Write([]byte("tool output")); err == nil || w.buf.Len() != 0 {
		t.Fatal("output exceeded limit")
	}
}

func TestMediaRevisionSurvivesReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "source.mp4")
	revision := func(content string) string {
		t.Helper()
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
		stamp := time.Unix(1700000000, 0)
		if err := os.Chtimes(path, stamp, stamp); err != nil {
			t.Fatal(err)
		}
		f, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		st, err := f.Stat()
		if err != nil {
			t.Fatal(err)
		}
		return mediaRevision(f, st)
	}
	first := revision("first")
	if revision("first") != first || revision("other") == first {
		t.Fatal("file version changed on reopen or reused after replacement")
	}
}

func TestKeyframeCuts(t *testing.T) {
	for _, tc := range []struct {
		name, packets   string
		start, duration float64
		want            []float64
	}{
		{"offset and variable GOP", "1.25,K_\n3,__\n5.25,K_\n9.25,K_\n15.75,K_\n", 1.25, 15, []float64{0, 8, 14.5, 15}},
		{"short video", "0,K_", 0, 2, []float64{0, 2}},
		{"no keyframes", "0,__\n6,__\n", 0, 13, nil},
		{"delayed start", "1,K_\n7,K_", 0, 12, nil},
		{"long middle gap", "0,K_\n26,K_", 0, 27, nil},
		{"long trailing gap", "0,K_\n6,K_", 0, 32, nil},
		{"unusable timestamp", "nan,K_", 0, 13, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := keyframeCuts([]byte(tc.packets), tc.start, tc.duration); !slices.Equal(got, tc.want) {
				t.Errorf("cuts = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestSourcePlaylistUsesKeyframeTimeline(t *testing.T) {
	f, err := os.CreateTemp(t.TempDir(), "source")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		t.Fatal(err)
	}
	var s playbackService
	s.init.Do(func() { s.slot = make(chan struct{}, 1) })
	s.profiles = []playbackInfo{{Kind: "video", Duration: 19, Revision: "rev", Compatible: "remux", cuts: []float64{0, 8.25, 16, 19}, source: st}}
	req := httptest.NewRequest("GET", "/preview?revision=rev&quality=source&path=a%26b&start=9", nil)
	rec := httptest.NewRecorder()
	if err := s.serve(rec, req, f, st, "playlist"); err != nil {
		t.Fatal(err)
	}
	for _, tag := range []string{"#EXT-X-TARGETDURATION:9", "#EXT-X-START:TIME-OFFSET=9.000", "#EXTINF:8.250000,", "#EXTINF:7.750000,", "#EXTINF:3.000000,", "path=a%26b&quality=source"} {
		if !strings.Contains(rec.Body.String(), tag) {
			t.Errorf("playlist missing %q: %s", tag, rec.Body.String())
		}
	}
	req.URL.RawQuery += "&part=3"
	if failure := s.serve(rec, req, f, st, "segment"); failure == nil || failure.Code != 400 {
		t.Fatalf("out-of-range segment: %v", failure)
	}
}
