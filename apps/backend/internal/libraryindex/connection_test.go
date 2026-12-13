package libraryindex

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReconnectRequiresCurrentReplacementAndSuccessfulScan(t *testing.T) {
	f := setup(t, nil)
	ctx := t.Context()
	check := func(want string) {
		t.Helper()
		report, err := f.Activity(ctx, []int64{1})
		if err != nil || len(report.Spaces) != 1 || report.Spaces[0].Connection != want || report.Spaces[0].Offline != (want != "") {
			t.Fatalf("want %q got %+v %v", want, report.Spaces, err)
		}
	}
	move := func() {
		t.Helper()
		if err := os.Rename(f.dir, filepath.Join(t.TempDir(), "old")); err != nil {
			t.Fatal(err)
		}
	}
	f.scan()
	check("")
	move()
	f.Notify(1)
	f.scan()
	check("offline")
	if _, err := f.ConnectionToken(ctx, 1, f.dir); err == nil {
		t.Fatal("missing storage accepted")
	}
	f.write("test.txt", "hello")
	f.Notify(1)
	f.scan()
	check("changed")
	old, err := f.ConnectionToken(ctx, 1, f.dir)
	if err != nil {
		t.Fatal(err)
	}
	move()
	f.write("new.txt", "original")
	if f.Reconnect(ctx, 1, f.dir, old) == nil || f.Reconnect(ctx, 1, f.dir, "") == nil {
		t.Fatal("accepted stale or empty confirmation")
	}
	f.Notify(1)
	f.scan()
	check("changed")
	token, err := f.ConnectionToken(ctx, 1, f.dir)
	if err != nil {
		t.Fatal(err)
	}
	if err = f.Reconnect(ctx, 1, f.dir, token); err != nil {
		t.Fatal(err)
	}
	check("checking")
	if f.Reconnect(ctx, 1, f.dir, token) == nil {
		t.Fatal("accepted duplicate")
	}
	f.scan()
	check("")
	if data, err := os.ReadFile(filepath.Join(f.dir, "new.txt")); err != nil || string(data) != "original" {
		t.Fatal("source changed", err)
	}
}
