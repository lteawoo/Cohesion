package browse

import (
	"context"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"testing/synctest"
)

func TestLargeListingCancellation(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "item"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	dir, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	var entries listingEntries
	for range 10 {
		batch := make([]os.DirEntry, 1024)
		for i := range batch {
			batch[i] = dir[0]
		}
		entries.add(batch, false)
	}
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		var calls atomic.Int32
		done := make(chan struct{})
		go func() {
			defer close(done)
			rows, err := entries.files(ctx, func(os.DirEntry) (os.FileInfo, error) {
				calls.Add(1)
				<-ctx.Done()
				return nil, ctx.Err()
			}, func(name string) string { return name })
			if rows != nil || err != context.Canceled {
				t.Errorf("partial listing: %d %v", len(rows), err)
			}
		}()
		synctest.Wait()
		before := calls.Load()
		cancel()
		<-done
		if before < 1 || before > 4 || calls.Load() != before {
			t.Fatalf("reads before/after cancel %d/%d", before, calls.Load())
		}
	})
}

func TestListingBatchesFilterAndSort(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "z"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{".hidden", "a", "b"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte("abc"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	dir, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	info, err := dir[1].Info()
	if err != nil {
		t.Fatal(err)
	}
	for _, onlyDirs := range []bool{false, true} {
		var entries listingEntries
		for range 6 {
			batch := make([]os.DirEntry, 0, 1024)
			for range 256 {
				batch = append(batch, dir...)
			}
			entries.add(batch, onlyDirs)
		}
		var calls atomic.Int32
		rows, err := entries.files(t.Context(), func(e os.DirEntry) (os.FileInfo, error) {
			calls.Add(1)
			if e.Name() == "a" {
				return nil, os.ErrNotExist
			}
			return info, nil
		}, func(name string) string { return "sub/" + name })
		names := []string{"z", "a", "b"}
		if onlyDirs {
			names = names[:1]
		}
		if err != nil || len(rows) != len(names)*1536 || int(calls.Load()) != len(rows) {
			t.Fatalf("rows %d, calls %d, err %v", len(rows), calls.Load(), err)
		}
		for i, row := range rows {
			name := names[i/1536]
			if row.Name != name || row.Path != "sub/"+name || row.IsDir != (name == "z") {
				t.Fatalf("row %d: %+v", i, row)
			}
			if name == "a" {
				if row.Size != 0 || !row.ModTime.IsZero() {
					t.Fatal("missing file metadata")
				}
			} else if row.Size != 3 || row.ModTime != info.ModTime() {
				t.Fatal("wrong metadata")
			}
		}
	}
}
