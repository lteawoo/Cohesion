package externalstorage

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"testing"
)

func TestSMBPathRejectsAmbiguousSegments(t *testing.T) {
	for _, path := range []string{"../private", "a/../private", "/root", "a//b", "a\\b", "file:stream", "\x00"} {
		if smbPath(path) {
			t.Errorf("accepted invalid SMB target %q", path)
		}
	}
	for _, path := range []string{"", "팀 자료", "first/second"} {
		if !smbPath(path) {
			t.Errorf("rejected share-relative path %q", path)
		}
	}
}

func TestSambaReadOnlyShare(t *testing.T) {
	host := os.Getenv("COHESION_TEST_SMB_HOST")
	if host == "" {
		t.Skip("set COHESION_TEST_SMB_HOST with a disposable Samba fixture")
	}
	config := Config{
		Name: "Samba fixture", Host: host, Share: "cohesion-test",
		Username: "cohesion_reader", Password: os.Getenv("COHESION_TEST_SMB_PASSWORD"),
	}
	entries, err := listSMB(context.Background(), config, "shared", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Path != "sample.txt" {
		t.Fatalf("unexpected folder listing: %+v", entries)
	}
	if _, err := openSMB(context.Background(), config, "shared", "../secret.txt"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("outside-root request: %v", err)
	}
	if _, err := openSMB(context.Background(), config, "", "blocked.txt"); !errors.Is(err, fs.ErrPermission) {
		t.Fatalf("unreadable file: %v", err)
	}
	remote, err := openSMB(context.Background(), config, "shared", "sample.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer remote.Close()
	content, err := io.ReadAll(remote)
	if err != nil || string(content) != "Cohesion SMB fixture\n" {
		t.Fatalf("download mismatch: %q (%v)", content, err)
	}
}
