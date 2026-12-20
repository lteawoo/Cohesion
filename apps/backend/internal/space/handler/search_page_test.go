package handler

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSearchPageBoundaries(t *testing.T) {
	h, index, db := setupIndexedSearchHandler(t)
	root := t.TempDir()
	for i := 0; i < 401; i++ {
		name := fmt.Sprintf("needle%03d.txt", i)
		if i >= 80 {
			name = "a-" + name
		}
		if err := os.WriteFile(filepath.Join(root, name), []byte("x"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, dir := range []string{"work", "work-old"} {
		if err := os.Mkdir(filepath.Join(root, dir), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, dir, "target.PDF"), []byte("abc"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"edge-a.txt", "edge-b.txt"} {
		file := filepath.Join(root, name)
		if err := os.WriteFile(file, []byte("abc"), 0600); err != nil {
			t.Fatal(err)
		}
		at := time.Unix(1700000000, 999900000)
		if err := os.Chtimes(file, at, at); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec("INSERT INTO space (space_name,space_path) VALUES (?,?)", "Docs", root); err != nil {
		t.Fatal(err)
	}
	access := &fakeSearchSpaceAccessService{allowedBySpace: map[int64]bool{1: true}}
	h.accountService = access
	startSearchWorker(t, index)
	get := func(q string, code int) ([]fileSearchResult, string) {
		t.Helper()
		r := withClaims(httptest.NewRequest("GET", "/api/search/files?"+q, nil), "tester")
		w := httptest.NewRecorder()
		if err := h.handleSearchFiles(w, r); err != nil {
			if err.Code != code {
				t.Fatal(err)
			}
			return nil, ""
		}
		if code != 200 {
			t.Fatalf("expected %d", code)
		}
		var page struct {
			Items      []fileSearchResult
			NextCursor string
			HasMore    bool
		}
		if err := json.Unmarshal(w.Body.Bytes(), &page); err != nil {
			t.Fatal(err)
		}
		if page.HasMore != (page.NextCursor != "") {
			t.Fatalf("inconsistent paging for %s", q)
		}
		return page.Items, page.NextCursor
	}
	for _, order := range []string{"relevance", "name", "-name", "size", "-size", "modTime", "-modTime"} {
		q := "q=needle&limit=80&sort=" + order
		seen := map[string]bool{}
		after := ""
		for i := 0; i < 6; i++ {
			rows, next := get(q+"&after="+url.QueryEscape(after), 200)
			if i == 0 && (order == "relevance" && rows[0].Name != "needle000.txt" || order == "name" && rows[0].Name != "a-needle080.txt" || order == "-name" && rows[0].Name != "needle079.txt") {
				t.Fatalf("unexpected first item for %s: %s", order, rows[0].Name)
			}
			if len(rows) != min(80, 401-i*80) {
				t.Fatalf("%s page %d size %d", order, i, len(rows))
			}
			for _, row := range rows {
				if seen[row.Path] {
					t.Fatal("duplicate", row.Path)
				}
				seen[row.Path] = true
			}
			after = next
		}
		if len(seen) != 401 || after != "" {
			t.Fatal(order, len(seen))
		}
	}
	rows, _ := get("q=target&spaceId=1&folder=work&ext=pdf&kind=document&minSize=3&maxSize=3&from=1", 200)
	if len(rows) != 1 || rows[0].Path != "work/target.PDF" {
		t.Fatal(rows)
	}
	_, cursor := get("q=needle&limit=1", 200)
	_, last := get("q=edge&sort=modTime&limit=1", 200)
	edge, _ := get("q=edge&sort=modTime&limit=1&after="+last, 200)
	if len(edge) != 1 || edge[0].Name != "edge-b.txt" {
		t.Fatalf("time boundary: %v", edge)
	}
	get("q=target&after="+cursor, 400)
	get("q=needle&after=invalid", 400)
	get("q=target&folder=work", 400)
	get("q=target&minSize=4&maxSize=3", 400)
	for _, q := range []string{"q=target&until=1", "q=target&minSize=4", "q=target&spaceId=2", "q=target&kind=folder", "q=target&ext=txt"} {
		if items, _ := get(q, 200); len(items) != 0 {
			t.Fatalf("%s: %v", q, items)
		}
	}
	indexed := h.searchIndexer
	h.searchIndexer = nil
	walked, _ := get("q=needle&after="+cursor+"&limit=1", 200)
	if len(walked) != 1 || walked[0].Name != "needle001.txt" {
		t.Fatal(walked)
	}
	h.searchIndexer = indexed
	access.allowedBySpace[1] = false
	rows, _ = get("q=needle&after="+cursor, 200)
	if len(rows) != 0 {
		t.Fatal("revoked results", rows)
	}
}
