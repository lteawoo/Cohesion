package libraryindex

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

func (f fixture) report(ids ...int64) ActivityReport {
	f.t.Helper()
	r, err := f.Activity(f.t.Context(), ids)
	if err != nil {
		f.t.Fatal(err)
	}
	return r
}

func TestActivityTracksWorkAndPreviewRevision(t *testing.T) {
	f := setup(t, func(context.Context, *os.File) ([]byte, error) { return []byte("jpeg"), nil })
	// This cached frame predates the new batch.
	f.write("existing.mkv", "1")
	f.scan()
	j, err := f.next(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if err = f.process(t.Context(), j); err != nil {
		t.Fatal(err)
	}
	before := f.report(1)
	f.write("movies/a.mp4", "a")
	f.write("movies/b.mp4", "b")
	f.NotifyPath(1, "movies")
	f.scan()
	start := f.report(1)
	if len(start.Active) != 1 || start.Active[0].Total != 2 || start.Active[0].Scope != "movies" || start.Active[0].Status != "queued" {
		t.Fatalf("batch %+v", start.Active)
	}
	if start.Spaces[0].Revision == before.Spaces[0].Revision || start.Recent[0].Kind != "scan" || start.Recent[0].Completed != 3 {
		t.Fatalf("scan %+v", start)
	}
	j, err = f.next(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	active := f.report(1).Active[0]
	if active.CurrentPath != j.name || active.Status != "running" || active.SpaceName != "test" {
		t.Fatal(active)
	}
	if err = f.process(t.Context(), j); err != nil {
		t.Fatal(err)
	}
	part := f.report(1)
	if part.Spaces[0].Revision != start.Spaces[0].Revision || part.Spaces[0].PreviewRevision != start.Spaces[0].PreviewRevision+1 || part.Active[0].Completed != 1 {
		t.Fatal(part)
	}
	j, err = f.next(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.db.Exec("UPDATE library_thumbnails SET state='failed' WHERE path=? AND state='running'", j.name); err != nil {
		t.Fatal(err)
	}
	partial := f.report(1)
	var last ActivityItem
	for _, v := range partial.Recent {
		if v.ID == active.ID {
			last = v
		}
	}
	if len(partial.Active) != 0 || last.Status != "partial" || last.Failed != 1 || last.Completed != 1 || len(last.FailurePaths) != 1 || last.FailurePaths[0] != j.name || last.FinishedAt == nil {
		t.Fatal(partial)
	}
	f.Notify(1)
	f.scan()
	if n := len(f.report(1).Recent); n != len(partial.Recent) {
		t.Fatalf("no-op produced history, got %d", n)
	}
	if err = f.Retry(t.Context(), 1); err != nil {
		t.Fatal(err)
	}
	v := f.report(1).Active[0]
	if v.Total != 1 || v.Failed != 0 || v.ID == last.ID {
		t.Fatal(v)
	}
}

func TestActivitySurvivesRequeueRestartAndRemoval(t *testing.T) {
	f := setup(t, nil)
	f.write("one.mkv", "one")
	f.write("two.mkv", "two")
	f.scan()
	initial := f.report(1).Active[0]
	j, err := f.next(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	svc, err := New(f.db, nil)
	if err != nil {
		t.Fatal(err)
	}
	f.Service = svc
	r := f.report(1)
	if len(r.Active) != 1 || r.Active[0].ID != initial.ID || r.Active[0].Total != 2 || r.Active[0].Status != "queued" {
		t.Fatal(r)
	}
	j, err = f.next(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.db.Exec("UPDATE library_thumbnails SET state='queued' WHERE path=?", j.name); err != nil {
		t.Fatal(err)
	}
	if v := f.report(1).Active[0]; v.Total != 2 || v.Failed != 0 || v.Completed != 0 {
		t.Fatal(v)
	}
	// Removing unprocessed work must not produce a successful history record.
	if _, err = f.db.Exec("DELETE FROM library_thumbnails"); err != nil {
		t.Fatal(err)
	}
	r = f.report(1)
	if len(r.Active) != 0 || len(r.Recent) != 1 || r.Recent[0].Kind != "scan" {
		t.Fatal(r)
	}
}

func TestActivityVisibilityScopeAndRetention(t *testing.T) {
	f := setup(t, nil)
	if _, err := f.db.Exec("INSERT INTO space(space_name,space_path) VALUES('private',?)", t.TempDir()); err != nil {
		t.Fatal(err)
	}
	v := f.startScan(1, map[string]bool{"media/a": true, "media/b": true})
	f.scanPosition(1, "media/b/frame.mkv", 7)
	active := f.report(1).Active
	if len(active) != 1 || active[0].Scope != "media" || active[0].CurrentPath != "media/b/frame.mkv" || active[0].Discovered != 7 {
		t.Fatal(active)
	}
	if r := f.report(2); len(r.Active) != 0 || len(r.Recent) != 0 || len(r.Spaces) != 1 || r.Spaces[0].SpaceID != 2 {
		t.Fatal(r)
	}
	f.endScan(1)
	for i := 0; i < 27; i++ {
		v.ID = strings.Repeat("a", i+1)
		if err := saveScan(t.Context(), f.db, v, 1, 0); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 24; i++ {
		v.SpaceID = 2
		if err := saveScan(t.Context(), f.db, v, 1, 0); err != nil {
			t.Fatal(err)
		}
	}
	r := f.report(1)
	if len(r.Recent) != 20 || len(r.Active) != 0 || r.Recent[0].ID != strings.Repeat("a", 27) {
		t.Fatal(r)
	}
	var count int
	if err := f.db.QueryRow("SELECT count(*) FROM library_activity").Scan(&count); err != nil || count != 40 {
		t.Fatal(count, err)
	}
	if _, err := f.db.Exec("UPDATE library_activity SET finished=? WHERE space_id=1", time.Now().Add(-2*time.Hour).UnixMilli()); err != nil {
		t.Fatal(err)
	}
	if r = f.report(1); len(r.Recent) != 0 {
		t.Fatal(r)
	}
}

// One space may have a steady stream of uploads to one folder while a batch
// in another folder reaches a terminal result.
func TestThumbnailActivitiesStayWithTheirFolder(t *testing.T) {
	f := setup(t, nil)
	for _, p := range []string{"여행/a.mkv", "가족/a.mkv", "root.mkv"} {
		f.write(p, "data")
	}
	f.scan()
	batch := func(rows []ActivityItem, scope string) ActivityItem {
		t.Helper()
		for _, row := range rows {
			if row.Kind == "thumbnail" && row.Scope == scope {
				return row
			}
		}
		t.Fatalf("missing %q in %+v", scope, rows)
		return ActivityItem{}
	}
	r := f.report(1)
	if len(r.Active) != 3 {
		t.Fatal(r.Active)
	}
	original := batch(r.Active, "여행")
	family := batch(r.Active, "가족")
	root := batch(r.Active, "")
	if root.Total != 1 || family.ID == original.ID || family.Total != 1 || original.Total != 1 {
		t.Fatal(r.Active)
	}
	transition := func(p, state string) {
		t.Helper()
		if _, err := f.db.Exec("UPDATE library_thumbnails SET state=? WHERE space_id=1 AND path=?", state, p); err != nil {
			t.Fatal(err)
		}
	}
	transition("여행/a.mkv", "running")
	r = f.report(1)
	if v := batch(r.Active, "여행"); v.ID != original.ID || v.CurrentPath != "여행/a.mkv" || v.Status != "running" {
		t.Fatal(v)
	}
	if v := batch(r.Active, "가족"); v.ID != family.ID || v.CurrentPath != "" || v.Status != "queued" {
		t.Fatal(v)
	}
	f.write("가족/b.mkv", "more")
	f.NotifyPath(1, "가족/b.mkv")
	f.scan()
	transition("여행/a.mkv", "failed")
	r = f.report(1)
	if len(r.Active) != 2 {
		t.Fatal(r.Active)
	}
	if v := batch(r.Recent, "여행"); v.ID != original.ID || v.Status != "failed" || v.Total != 1 || len(v.FailurePaths) != 1 || v.FailurePaths[0] != "여행/a.mkv" {
		t.Fatal(v)
	}
	if v := batch(r.Active, "가족"); v.ID != family.ID || v.Total != 2 || v.Failed != 0 || len(v.FailurePaths) != 0 {
		t.Fatal(v)
	}
	if _, err := f.db.Exec("DELETE FROM library_thumbnails WHERE path='root.mkv'"); err != nil {
		t.Fatal(err)
	}
	if v := f.report(1).Active; len(v) != 1 || v[0].Scope != "가족" || v[0].Total != 2 {
		t.Fatal(v)
	}
	for i := range 2 {
		j, err := f.next(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		transition(j.name, "ready")
		if i == 0 && batch(f.report(1).Active, "가족").Completed != 1 {
			t.Fatal("family progress lost")
		}
	}
	r = f.report(1)
	if len(r.Active) != 0 || r.Recent[0].ID != family.ID || r.Recent[0].Completed != 2 || r.Recent[0].Status != "completed" {
		t.Fatal(r)
	}
}
