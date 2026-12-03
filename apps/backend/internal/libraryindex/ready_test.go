package libraryindex

import (
	"reflect"
	"testing"
)

func TestReadyPreviewsDoesNotScheduleOrReorderFiles(t *testing.T) {
	f := setup(t, nil)
	_, err := f.db.Exec("INSERT INTO library_thumbnails(space_id,path,folder,version,state) VALUES (1,'cover.jpg','','v1','ready'),(1,'clip.mkv','','v2','queued'),(1,'.hidden','','v3','ready')")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		got, err := f.ReadyPreviews(t.Context(), 1, []string{"cover.jpg", "not-indexed.mp4", "clip.mkv", ".hidden", "../other"})
		if err != nil || !reflect.DeepEqual(got, map[string]string{"cover.jpg": previewToken("v1")}) {
			t.Fatalf("ready %v, error %v", got, err)
		}
	}
	var count, priority int
	if err := f.db.QueryRow("SELECT count(*), sum(priority) FROM library_thumbnails").Scan(&count, &priority); err != nil || count != 3 || priority != 0 {
		t.Fatalf("rows %d, priority %d, error %v", count, priority, err)
	}
}
