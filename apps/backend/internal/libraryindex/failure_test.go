package libraryindex

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestThumbnailFailureClassification(t *testing.T) {
	for _, v := range []struct {
		err  error
		want ThumbnailFailure
	}{
		{exec.ErrNotFound, FailureToolMissing}, {context.DeadlineExceeded, FailureTimeout},
		{&os.PathError{Op: "open", Path: "/secret/private.mkv", Err: os.ErrPermission}, FailureReadDenied},
		{errors.Join(FailureTooLarge, ErrUnsupportedThumbnail), FailureTooLarge},
		{ErrUnsupportedThumbnail, FailureUnsupported}, {nil, FailureDecodeFailed},
		{fmt.Errorf("private rebuild: %w", FailureToolIncompatible), FailureToolIncompatible},
		{errors.New("private failure at /secret/private.mkv"), FailureUnknown},
		{ThumbnailFailure("/private/error"), FailureUnknown},
	} {
		if got := thumbnailFailure(v.err); got != v.want {
			t.Errorf("%v => %q, want %q", v.err, got, v.want)
		}
	}
}

func TestFailureReasonsBoundedDurableAndRetryable(t *testing.T) {
	f := setup(t, func(context.Context, *os.File) ([]byte, error) {
		return nil, errors.Join(FailureToolMissing, errors.New("stderr from /private/tool"))
	})
	for i := 0; i < 8; i++ {
		f.write(fmt.Sprintf("videos/%d.mkv", i), "video")
	}
	f.scan()
	for i := 0; i < 8; i++ {
		j, err := f.next(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if err = f.process(t.Context(), j); err != nil {
			t.Fatal(err)
		}
	}
	svc, err := New(f.db, nil)
	if err != nil {
		t.Fatal(err)
	}
	f.Service = svc
	report := f.report(1)
	row := report.Recent[0]
	if row.Kind != "thumbnail" || row.Failed != 8 || len(row.FailureReasons) != 5 || len(row.FailurePaths) != 5 {
		t.Fatal(row)
	}
	for _, path := range row.FailurePaths {
		if row.FailureReasons[path] != FailureToolMissing {
			t.Fatal(row)
		}
	}
	data, err := json.Marshal(report)
	if err != nil || strings.Contains(string(data), "/private/") {
		t.Fatal(string(data), err)
	}
	if err = f.Retry(t.Context(), 1); err != nil {
		t.Fatal(err)
	}
	var stale int
	if err = f.db.QueryRow("SELECT count(*) FROM library_thumbnails WHERE state!='queued' OR failure_reason!='unknown' OR attempts!=0").Scan(&stale); err != nil || stale != 0 {
		t.Fatal(stale, err)
	}
	report = f.report(1)
	if len(report.Active) != 1 || report.Recent[0].ID != row.ID || len(report.Recent[0].FailureReasons) != 5 {
		t.Fatal(report)
	}
	// A previous release or a manually edited database may lack a usable code.
	if _, err = f.db.Exec("UPDATE library_activity_failures SET reason='/secret/error'"); err != nil {
		t.Fatal(err)
	}
	for _, reason := range f.report(1).Recent[0].FailureReasons {
		if reason != FailureUnknown {
			t.Fatal(reason)
		}
	}
}
