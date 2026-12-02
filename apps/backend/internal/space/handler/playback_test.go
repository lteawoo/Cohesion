package handler

import (
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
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
