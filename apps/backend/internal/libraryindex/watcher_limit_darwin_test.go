package libraryindex

import (
	"fmt"
	"os"
	"os/exec"
	"testing"

	"golang.org/x/sys/unix"
)

func TestCatalogWatchLimit(t *testing.T) {
	// Keep the descriptor limit local to this test, including under -race.
	if os.Getenv("COHESION_TEST_WATCH_LIMIT") != "1" {
		cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestCatalogWatchLimit$")
		cmd.Env = append(os.Environ(), "COHESION_TEST_WATCH_LIMIT=1")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		return
	}
	f := setup(t, nil)
	if err := unix.Setrlimit(unix.RLIMIT_NOFILE, &unix.Rlimit{Cur: 256, Max: 256}); err != nil {
		t.Fatal(err)
	}
	f.write("record-first.txt", "one")
	if err := f.replaceWatcher(t.Context()); err != nil {
		t.Fatal(err)
	}
	defer func() { f.watcher.stop() }()
	f.scan()
	for i := 0; i < 400; i++ {
		f.write(fmt.Sprintf("added/record-%d.txt", i), "two")
	}
	check := func(want int) {
		t.Helper()
		f.Notify(0)
		f.scan()
		got, err := f.Search(t.Context(), []int64{1}, "record", 500)
		if err != nil || len(got) != want {
			t.Fatalf("found %d, want %d: %v", len(got), want, err)
		}
		rows, err := f.ProcessingSpaces(t.Context(), func(string) (bool, error) { return false, nil })
		if err != nil || len(rows) != 1 || rows[0].Diagnostics.Watch != "degraded" {
			t.Fatal(rows, err)
		}
		if n := openCopies(t, f.dir+"/record-first.txt"); n != 0 {
			t.Fatalf("retained %d file watches", n)
		}
	}
	check(401)
	f.write("record-next.txt", "three")
	check(402)
}
