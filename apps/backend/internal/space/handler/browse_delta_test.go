package handler

import (
	"slices"
	"taeu.kr/cohesion/internal/browse"
	"testing"
	"time"
)

func TestListingSnapshots(t *testing.T) {
	var cache listingSnapshots
	key := listingKey{1, 2, "/space", "docs"}
	rows := []browse.FileInfo{{Name: "a"}, {Name: "b"}, {Name: "c"}, {Name: "d"}, {Name: "e"}, {Name: "f"}}
	now := time.Now()
	token, delta := cache.update(key, "start", rows, now)
	if token == "" || delta != nil {
		t.Fatal("expected full listing")
	}
	for _, other := range []listingKey{{2, 2, "/space", "docs"}, {1, 3, "/space", "docs"}, {1, 2, "/other", "docs"}, {1, 2, "/space", "pictures"}} {
		if _, d := cache.update(other, token, rows, now); d != nil {
			t.Fatal("wrong scope")
		}
	}
	next := slices.Clone(rows)
	next[0] = browse.FileInfo{Name: "z", IsDir: true}
	next[3].Size = 7
	tok, d := cache.update(key, token, next, now)
	if d == nil || d.Base != token || !slices.Equal(d.Remove, []int{0, 3}) || len(d.Put) != 2 || d.Put[0].Index != 0 || d.Put[1].Index != 3 || d.Put[1].File.Size != 7 {
		t.Fatalf("bad delta %+v", d)
	}
	tok, d = cache.update(key, tok, next, now)
	if d == nil || len(d.Put)+len(d.Remove) != 0 {
		t.Fatal("unchanged")
	}
	if _, d = cache.update(key, tok, nil, now); d != nil {
		t.Fatal("large deletion")
	}
	tok, _ = cache.update(key, "start", rows, now)
	if _, d = cache.update(key, tok, rows, now.Add(time.Hour)); d != nil {
		t.Fatal("expired")
	}
	tok, _ = cache.update(key, "start", rows, now)
	for range 8 {
		cache.update(key, "start", rows, now)
	}
	if _, d = cache.update(key, tok, rows, now); d != nil {
		t.Fatal("evicted")
	}
	if tok, _ = cache.update(key, "start", make([]browse.FileInfo, 120001), now); tok != "" {
		t.Fatal("oversize")
	}
}
