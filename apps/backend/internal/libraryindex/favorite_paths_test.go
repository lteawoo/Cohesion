package libraryindex

import (
	"slices"
	"testing"
)

func TestFavoriteSubtreeMoveAndRemoval(t *testing.T) {
	f := setup(t, nil)
	ctx := t.Context()
	if _, err := f.db.Exec("INSERT INTO space(space_name,space_path) VALUES('second',?)", t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec("INSERT INTO users(username,password_hash,nickname) VALUES('first','hash','a'),('second','hash','b')"); err != nil {
		t.Fatal(err)
	}
	for _, item := range []struct {
		user, space int
		path        string
	}{
		{1, 1, "봄_%"}, {1, 1, "봄_%/1.pdf"}, {2, 1, "봄_%/1.pdf"},
		{1, 1, "봄_%2/keep"}, {2, 1, "봄A9"}, {1, 2, "shelf"}, {2, 2, "shelf/obsolete"},
	} {
		if _, err := f.db.Exec("INSERT INTO library_favorites(user_id,space_id,path,is_dir,pinned_at) VALUES(?,?,?,0,17)", item.user, item.space, item.path); err != nil {
			t.Fatal(err)
		}
	}
	check := func(want ...string) {
		t.Helper()
		rows, err := f.db.Query("SELECT user_id||':'||space_id||':'||path FROM library_favorites WHERE pinned_at=17 ORDER BY user_id, space_id, path")
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var got []string
		for rows.Next() {
			var path string
			if err := rows.Scan(&path); err != nil {
				t.Fatal(err)
			}
			got = append(got, path)
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(got, want) {
			t.Fatalf("favorites %v, want %v", got, want)
		}
	}
	if err := f.MoveLibraryPaths(ctx, 1, "봄_%", 2, "shelf", "shelf"); err != nil {
		t.Fatal(err)
	}
	check("1:1:봄_%2/keep", "1:2:shelf", "1:2:shelf/1.pdf", "2:1:봄A9", "2:2:shelf/1.pdf")
	if err := f.MoveLibraryPaths(ctx, 2, "shelf", 2, "shelf", "shelf"); err != nil {
		t.Fatal(err)
	}
	if err := f.RemoveLibraryPaths(ctx, 2, "shelf"); err != nil {
		t.Fatal(err)
	}
	check("1:1:봄_%2/keep", "2:1:봄A9")
}
