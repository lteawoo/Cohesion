package main

import (
	"database/sql"
	"testing"

	"taeu.kr/cohesion/internal/libraryindex"
	"taeu.kr/cohesion/internal/space"
	spacehandler "taeu.kr/cohesion/internal/space/handler"
)

func testLibraryIndex(t *testing.T, db *sql.DB, spaces *space.Service) *libraryindex.Service {
	t.Helper()
	index, err := libraryindex.New(db, spacehandler.RenderVideoThumbnail, spaces.OverlapsDownloadStorage)
	if err != nil {
		t.Fatal(err)
	}
	return index
}
