package libraryindex

import (
	"testing"
	"time"
)

func TestWatcherRecoveryAndProgress(t *testing.T) {
	f := setup(t, nil)
	if err := f.replaceWatcher(t.Context()); err != nil {
		t.Fatal(err)
	}
	defer f.watcher.stop()
	f.write("one.png", "1")
	f.write("two.png", "2")
	f.scan()
	read := func() Diagnostics {
		rows, err := f.ProcessingSpaces(t.Context(), func(string) (bool, error) { return false, nil })
		if err != nil || len(rows) != 1 {
			t.Fatal(rows, err)
		}
		return rows[0].Diagnostics
	}
	f.watcher.faults.Store(f.dir, true)
	if d := read(); d.Watch != "degraded" || d.LastIndexed == 0 {
		t.Fatal(d)
	}
	f.Notify(1)
	f.scan()
	if d := read(); d.Watch != "healthy" || d.ETA != 0 {
		t.Fatal(d)
	}
	if _, err := f.next(t.Context()); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	m := f.metricsFor(1)
	m.samples = []time.Time{now.Add(-4 * time.Second), now.Add(-2 * time.Second), now}
	if d := read(); d.ETA == 0 || d.PerSecond <= 0 {
		t.Fatal(d)
	}
	report, err := f.Activity(t.Context(), []int64{1})
	if err != nil || len(report.Active) != 1 || report.Active[0].ETA == 0 {
		t.Fatal(report, err)
	}
	if hidden, err := f.Activity(t.Context(), []int64{2}); err != nil || len(hidden.Active) != 0 || hidden.AdminAlerts != 0 {
		t.Fatal(hidden, err)
	}
	if _, err := f.db.Exec("UPDATE library_thumbnails SET state='queued',next_attempt=?", now.Add(time.Minute).UnixMilli()); err != nil {
		t.Fatal(err)
	}
	if d := read(); d.ThumbnailStalled || d.ETA != 0 || d.NextRetry == 0 {
		t.Fatal(d)
	}
}

func TestDiagnosticStalls(t *testing.T) {
	f := setup(t, nil)
	f.startScan(1, map[string]bool{".": true})
	now := time.Now()
	old := now.Add(-3 * time.Minute)
	f.metricsFor(1).scan = old
	f.lastWork = old
	lag := timing{queued: old.UnixMilli()}
	if d := f.diagnose(1, false, lag, now); !d.ThumbnailStalled || !d.ScanStalled {
		t.Fatal(d)
	}
	if d := f.diagnose(1, true, lag, now); d.ThumbnailStalled || d.ScanStalled {
		t.Fatal(d)
	}
	f.endScan(1)
	f.lastWork = now
	for _, v := range []timing{{}, lag, {queued: now.Add(time.Minute).UnixMilli()}} {
		if d := f.diagnose(1, false, v, now); d.ThumbnailStalled || d.ScanStalled {
			t.Fatal(d)
		}
	}
	if d := f.diagnose(1, false, timing{running: old.UnixMilli()}, now); !d.ThumbnailStalled {
		t.Fatal(d)
	}
}
