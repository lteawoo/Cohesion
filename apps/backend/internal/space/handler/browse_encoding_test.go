package handler

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"taeu.kr/cohesion/internal/browse"
)

func TestBrowseListEncoding(t *testing.T) {
	files := make([]browse.FileInfo, browseCompressionThreshold)
	files[0] = browse.FileInfo{Name: "한글", Path: "folder/한글", IsDir: true}
	files[len(files)-1] = browse.FileInfo{Name: "a & b", Path: "folder/a & b", Size: 72}
	for _, tc := range []struct {
		accept string
		small  bool
		want   string
	}{
		{"", false, ""}, {"gzip", true, ""}, {"gzip", false, "gzip"}, {"br, GZIP", false, "gzip"},
		{"gzip;q=0, *;q=1", false, ""}, {"gzip;q=0.4, identity;q=1", false, ""},
		{"gzip, identity;q=0", true, "gzip"}, {"*;q=0", false, "406"},
	} {
		t.Run(tc.accept+tc.want, func(t *testing.T) {
			req := httptest.NewRequest("GET", "/", nil)
			req.Header.Set("Accept-Encoding", tc.accept)
			rec := httptest.NewRecorder()
			rec.Header().Set("Vary", "Origin")
			rows := files
			if tc.small {
				rows = files[:len(files)-1]
			}
			got := writeBrowseList(rec, req, rows)
			if tc.want == "406" {
				if got == nil || got.Code != http.StatusNotAcceptable || rec.Body.Len() != 0 {
					t.Fatalf("unexpected rejection: %v", got)
				}
				return
			}
			if got != nil || rec.Header().Get("Content-Encoding") != tc.want || !slices.Equal(rec.Header().Values("Vary"), []string{"Origin", "Accept-Encoding"}) {
				t.Fatalf("response %v %v", got, rec.Header())
			}
			var body io.Reader = rec.Body
			if tc.want == "gzip" {
				gz, err := gzip.NewReader(body)
				if err != nil {
					t.Fatal(err)
				}
				defer gz.Close()
				body = gz
			}
			want, err := json.Marshal(rows)
			if err != nil {
				t.Fatal(err)
			}
			actual, err := io.ReadAll(body)
			if err != nil || !bytes.Equal(actual, append(want, '\n')) {
				t.Fatalf("JSON changed or incomplete: %v", err)
			}
		})
	}
}
