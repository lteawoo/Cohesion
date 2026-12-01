package fsops

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestRenameThroughDirectoriesPreservesDarwinACL(t *testing.T) {
	source, staged := metadataTestDirectories(t)
	t.Run("preserve deny", func(t *testing.T) {
		original := writeMetadataTestFile(t, source.Name(), "original", "old")
		payload := writeMetadataTestFile(t, staged.Name(), "payload", "new")
		setDarwinACL(t, original, "everyone deny read")
		if err := PreserveFileMetadata(source, "original", staged, "payload"); err != nil {
			t.Fatal(err)
		}
		if _, err := os.ReadFile(payload); !errors.Is(err, os.ErrPermission) {
			t.Fatalf("staged file read returned %v", err)
		}
		if err := RenameReplace(staged, "payload", source, "original"); err != nil {
			t.Fatal(err)
		}
		if _, err := os.ReadFile(original); !errors.Is(err, os.ErrPermission) {
			t.Fatalf("published file read returned %v", err)
		}
	})
	t.Run("remove extra ACL", func(t *testing.T) {
		writeMetadataTestFile(t, source.Name(), "plain", "old")
		payload := writeMetadataTestFile(t, staged.Name(), "restricted", "new")
		setDarwinACL(t, payload, "everyone deny read")
		if err := PreserveFileMetadata(source, "plain", staged, "restricted"); err != nil {
			t.Fatal(err)
		}
		if data, err := os.ReadFile(payload); err != nil || string(data) != "new" {
			t.Fatalf("staged file read = %q, %v", data, err)
		}
	})
}

func TestRenameThroughDirectoriesPreservesInheritedDarwinACL(t *testing.T) {
	source, staged := metadataTestDirectories(t)
	setDarwinACL(t, source.Name(), "everyone deny read,file_inherit,only_inherit")
	if err := CheckStagingParent(source); err != nil {
		t.Fatalf("file-only deny-read should allow staging: %v", err)
	}
	template := writeMetadataTestFile(t, source.Name(), ".empty-template", "")
	writeMetadataTestFile(t, staged.Name(), "payload", "new")
	if err := CopyNewFileMetadata(source, ".empty-template", staged, "payload"); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(template); err != nil {
		t.Fatal(err)
	}
	if err := RenameNoReplace(staged, "payload", source, "created"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.ReadFile(filepath.Join(source.Name(), "created")); !errors.Is(err, os.ErrPermission) {
		t.Fatalf("new file with inherited ACL read returned %v", err)
	}
}

func TestRenameThroughDirectoriesRejectsUnsafeDarwinInheritance(t *testing.T) {
	for _, acl := range []string{
		"everyone deny delete,directory_inherit,limit_inherit,only_inherit",
		"everyone allow list,directory_inherit,only_inherit",
		"everyone deny delete,file_inherit,only_inherit",
		"everyone deny delete_child",
	} {
		t.Run(acl, func(t *testing.T) {
			parent, _ := metadataTestDirectories(t)
			if err := CheckStagingParent(parent); err != nil {
				t.Fatalf("ordinary directory should allow staging: %v", err)
			}
			setDarwinACL(t, parent.Name(), acl)
			if err := CheckStagingParent(parent); !errors.Is(err, errors.ErrUnsupported) {
				t.Fatalf("unsafe inherited access rules returned %v", err)
			}
			entries, err := os.ReadDir(parent.Name())
			if err != nil || len(entries) != 0 {
				t.Fatalf("staging preflight created entries: %v, %v", entries, err)
			}
		})
	}
}

func setDarwinACL(t *testing.T, path, acl string) {
	t.Helper()
	if output, err := exec.Command("/bin/chmod", "+a", acl, path).CombinedOutput(); err != nil {
		t.Fatalf("set ACL on %s: %v: %s", path, err, output)
	}
}
