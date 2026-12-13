package servicemanager

import (
	"testing"
	"time"
)

func TestRapidFailureLimit(t *testing.T) {
	dir := t.TempDir()
	now := time.Unix(1000, 0)
	for i := 0; i < 4; i++ {
		if _, e := TrackLaunch(dir, now); e != nil {
			t.Fatal(e)
		}
	}
	if _, e := TrackLaunch(dir, now.Add(119*time.Second)); e == nil {
		t.Fatal("rapid retry allowed")
	}
	cleanup, e := TrackLaunch(dir, now.Add(120*time.Second))
	if e != nil {
		t.Fatal(e)
	}
	cleanup()
}
