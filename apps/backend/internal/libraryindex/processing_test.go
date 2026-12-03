package libraryindex

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
)

func TestProcessingFailuresRemainUntilSuccess(t *testing.T) {
	f := setup(t, func(context.Context, *os.File) ([]byte, error) { return nil, FailureTooLarge })
	f.write("one.png", "one")
	f.write("two.png", "two")
	f.scan()
	for range 2 {
		j, err := f.next(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if err = f.process(t.Context(), j); err != nil {
			t.Fatal(err)
		}
	}
	check := func(pending, running, failed, retryable int) {
		t.Helper()
		spaces, err := f.ProcessingSpaces(t.Context(), func(string) (bool, error) { return false, nil })
		if err != nil || len(spaces) != 1 {
			t.Fatal(spaces, err)
		}
		v := spaces[0]
		if v.Pending != pending || v.Running != running || v.Failed != failed || v.Retryable != retryable {
			t.Fatal(v)
		}
	}
	check(0, 0, 2, 2)
	var wg sync.WaitGroup
	for range 2 {
		wg.Go(func() {
			if err := f.Retry(t.Context(), 1); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	check(2, 0, 2, 0)
	page, err := f.ProcessingFailures(t.Context(), 1, "", 1)
	if err != nil || len(page.Items) != 1 || page.Items[0].Path != "one.png" || page.Items[0].Reason != FailureTooLarge || page.Items[0].State != "queued" {
		t.Fatal(page, err)
	}
	after, ok := ParseFailureCursor(page.NextCursor)
	if !ok || after != "one.png" {
		t.Fatal(page)
	}
	second, err := f.ProcessingFailures(t.Context(), 1, after, 1)
	if err != nil || second.NextCursor != "" || len(second.Items) != 1 || second.Items[0].Path != "two.png" {
		t.Fatal(second, err)
	}
	j, err := f.next(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	check(1, 1, 2, 0)
	f.render = func(context.Context, *os.File) ([]byte, error) { return nil, errors.New("busy") }
	if err = f.process(t.Context(), j); err != nil {
		t.Fatal(err)
	}
	check(2, 0, 2, 0)
	retried, err := New(f.db, func(context.Context, *os.File) ([]byte, error) { return []byte("jpeg"), nil })
	if err != nil {
		t.Fatal(err)
	}
	f.Service = retried
	if _, err = f.db.Exec("UPDATE library_thumbnails SET next_attempt=0"); err != nil {
		t.Fatal(err)
	}
	for i := range 2 {
		j, err := f.next(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if err = f.process(t.Context(), j); err != nil {
			t.Fatal(err)
		}
		check(1-i, 0, 1-i, 0)
	}
	page, err = f.ProcessingFailures(t.Context(), 1, "", 50)
	if err != nil || len(page.Items) != 0 {
		t.Fatal(page, err)
	}
}

func TestProcessingSummaryUsesOutstandingIndex(t *testing.T) {
	f := setup(t, nil)
	rows, err := f.db.Query("EXPLAIN QUERY PLAN " + processingCounts)
	if err != nil {
		t.Fatal(err)
	}
	var plan string
	for rows.Next() {
		var a, b, c int
		var line string
		if err = rows.Scan(&a, &b, &c, &line); err != nil {
			t.Fatal(err)
		}
		plan += "\n" + line
	}
	if err = rows.Err(); err != nil {
		t.Fatal(err)
	}
	rows.Close()
	if !strings.Contains(plan, "COVERING INDEX library_processing_counts") {
		t.Fatal(plan)
	}
	v, err := f.ProcessingSpaces(t.Context(), func(string) (bool, error) { return false, nil })
	if err != nil || len(v) != 1 || v[0].Pending != 0 || v[0].Running != 0 || v[0].Failed != 0 {
		t.Fatal(v, err)
	}
}

func TestProcessingFailureSurvivesSourceReplacement(t *testing.T) {
	f := setup(t, func(context.Context, *os.File) ([]byte, error) { return nil, FailureUnsupported })
	f.write("clip.mp4", "bad")
	f.scan()
	j, err := f.next(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if err = f.process(t.Context(), j); err != nil {
		t.Fatal(err)
	}
	f.write("clip.mp4", "replacement")
	f.NotifyPath(1, "clip.mp4")
	f.scan()
	page, err := f.ProcessingFailures(t.Context(), 1, "", 10)
	if err != nil || len(page.Items) != 1 || page.Items[0].State != "queued" || page.Items[0].Reason != FailureUnsupported {
		t.Fatal(page, err)
	}
	if err = os.Remove(f.dir + "/clip.mp4"); err != nil {
		t.Fatal(err)
	}
	f.NotifyPath(1, "clip.mp4")
	f.scan()
	page, err = f.ProcessingFailures(t.Context(), 1, "", 10)
	if err != nil || len(page.Items) != 0 {
		t.Fatal(page, err)
	}
}
