package libraryindex

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestCatalogBulkMovesAndRecovery(t *testing.T) {
	f := setup(t, nil)
	check := func() {
		t.Helper()
		var want, got []string
		err := filepath.WalkDir(f.dir, func(p string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			rel, err := filepath.Rel(f.dir, p)
			want = append(want, filepath.ToSlash(rel))
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		results, err := f.Search(t.Context(), []int64{1}, "record", 1024)
		if err != nil {
			t.Fatal(err)
		}
		for _, result := range results {
			got = append(got, result.Path)
		}
		slices.Sort(want)
		slices.Sort(got)
		if len(got) != len(want) {
			t.Fatalf("found %d files, want %d", len(got), len(want))
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("result %d = %q, want %q", i, got[i], want[i])
			}
		}
	}
	for i := range 32 {
		for j := range 8 {
			f.write(fmt.Sprintf("batch/%02d/record-%d.txt", i, j), "data")
		}
	}
	f.scan()
	check()
	for i := range 32 {
		from := fmt.Sprintf("batch/%02d", i)
		to := fmt.Sprintf("moved-%02d", i)
		if err := os.Rename(filepath.Join(f.dir, from), filepath.Join(f.dir, to)); err != nil {
			t.Fatal(err)
		}
		f.NotifyPath(1, from)
		f.NotifyPath(1, to)
		if i%2 == 0 {
			if err := os.RemoveAll(filepath.Join(f.dir, to)); err != nil {
				t.Fatal(err)
			}
		}
	}
	f.scan()
	check()

	held := filepath.Join(t.TempDir(), "held")
	if err := os.Rename(f.dir, held); err != nil {
		t.Fatal(err)
	}
	restarted, err := New(f.db, nil)
	if err != nil {
		t.Fatal(err)
	}
	f.Service = restarted
	f.scan()
	if !f.status().Offline {
		t.Fatal("missing root was not marked offline")
	}
	if got, err := f.Search(t.Context(), []int64{1}, "record", 1024); err != nil || len(got) != 0 {
		t.Fatalf("offline results = %d, error %v", len(got), err)
	}
	if err := os.RemoveAll(filepath.Join(held, "moved-01")); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(held, f.dir); err != nil {
		t.Fatal(err)
	}
	f.write("record-new.txt", "restored")
	f.NotifyPath(1, "record-new.txt")
	f.scan()
	check()
}

func TestWaitForWorkCancellationAndPersistedRetry(t *testing.T) {
	f := setup(t, nil)
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if err := f.waitForWork(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("idle cancellation returned %v", err)
	}
	f.write("retry.jpg", "data")
	f.scan()
	restarted, err := New(f.db, nil)
	if err != nil {
		t.Fatal(err)
	}
	due := time.Now().Add(80 * time.Millisecond).Truncate(time.Millisecond)
	if _, err := f.db.Exec("UPDATE library_thumbnails SET next_attempt=?", due.UnixMilli()); err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithTimeout(t.Context(), 5*time.Second)
	defer stop()
	if err := restarted.waitForWork(ctx); err != nil {
		t.Fatal(err)
	}
	if time.Now().Before(due) {
		t.Fatal("worker woke before retry deadline")
	}
	if job, err := restarted.next(ctx); err != nil || job.name != "retry.jpg" {
		t.Fatalf("retry job %q, error %v", job.name, err)
	}
}
