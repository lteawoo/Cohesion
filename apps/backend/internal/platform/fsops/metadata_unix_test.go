//go:build darwin || linux

package fsops

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"
)

func TestRenameThroughDirectoriesPreservesUnixModeGroupAndExtendedAttributes(t *testing.T) {
	source, staged := metadataTestDirectories(t)
	original := writeMetadataTestFile(t, source.Name(), "original", "old")
	payload := writeMetadataTestFile(t, staged.Name(), "payload", "new")
	if err := os.Chmod(original, 0640); err != nil {
		t.Fatal(err)
	}
	var want unix.Stat_t
	if err := unix.Stat(original, &want); err != nil {
		t.Fatal(err)
	}
	groups, err := os.Getgroups()
	if err != nil {
		t.Fatal(err)
	}
	for _, group := range groups {
		if uint32(group) != want.Gid {
			if err := os.Chown(original, -1, group); err != nil {
				t.Fatal(err)
			}
			want.Gid = uint32(group)
			break
		}
	}
	if err := unix.Setxattr(original, "user.cohesion", []byte("preserve"), 0); err != nil {
		t.Fatal(err)
	}
	if err := unix.Setxattr(original, "user.cohesion-empty", nil, 0); err != nil {
		t.Fatal(err)
	}
	if err := unix.Setxattr(payload, "user.cohesion-stale", []byte("remove"), 0); err != nil {
		t.Fatal(err)
	}
	if err := PreserveFileMetadata(source, "original", staged, "payload"); err != nil {
		t.Fatal(err)
	}
	if err := RenameReplace(staged, "payload", source, "original"); err != nil {
		t.Fatal(err)
	}
	var got unix.Stat_t
	if err := unix.Stat(original, &got); err != nil {
		t.Fatal(err)
	}
	if got.Mode != want.Mode || got.Gid != want.Gid || got.Uid != want.Uid {
		t.Fatalf("mode and owner/group = %o %d/%d, want %o %d/%d", got.Mode, got.Uid, got.Gid, want.Mode, want.Uid, want.Gid)
	}
	buf := make([]byte, 16)
	if n, err := unix.Getxattr(original, "user.cohesion", buf); err != nil || string(buf[:n]) != "preserve" {
		t.Fatalf("extended attribute = %q, %v", buf, err)
	}
	if n, err := unix.Getxattr(original, "user.cohesion-empty", buf); err != nil || n != 0 {
		t.Fatalf("empty extended attribute = %d, %v", n, err)
	}
	if _, err := unix.Getxattr(original, "user.cohesion-stale", buf); err == nil {
		t.Fatal("unexpected staged extended attribute")
	}
}

func TestRenameThroughDirectoriesRejectsSymlinkAndSetIDDestination(t *testing.T) {
	source, staged := metadataTestDirectories(t)
	original := writeMetadataTestFile(t, source.Name(), "original", "old")
	writeMetadataTestFile(t, staged.Name(), "payload", "new bytes")
	if err := os.Symlink(original, filepath.Join(source.Name(), "link")); err != nil {
		t.Fatal(err)
	}
	if err := PreserveFileMetadata(source, "link", staged, "payload"); !errors.Is(err, unix.ELOOP) {
		t.Fatalf("symlink original returned %v", err)
	}
	if err := os.Chmod(original, 0700|os.ModeSetuid); err != nil {
		t.Fatal(err)
	}
	if err := PreserveFileMetadata(source, "original", staged, "payload"); !errors.Is(err, errors.ErrUnsupported) {
		t.Fatalf("setuid original returned %v", err)
	}
}
