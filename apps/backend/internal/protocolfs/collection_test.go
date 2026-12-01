package protocolfs

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReplaceCollectionRestoresDestinationOnPublishFailure(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "existing"), 0755); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(root, "existing", "owner.txt")
	if err := os.WriteFile(target, []byte("original"), 0644); err != nil {
		t.Fatal(err)
	}
	old, err := Resolve(root, "disappeared")
	if err != nil {
		t.Fatal(err)
	}
	defer old.Dir.Close()
	dest, err := Resolve(root, "existing")
	if err != nil {
		t.Fatal(err)
	}
	defer dest.Dir.Close()
	if err := replaceCollection(old, dest); err == nil {
		t.Fatal("missing source published")
	}
	got, err := os.ReadFile(target)
	if err != nil || string(got) != "original" {
		t.Fatalf("restored bytes=%q err=%v", got, err)
	}
	entries, err := os.ReadDir(root)
	if err != nil || len(entries) != 1 {
		t.Fatalf("staging cleanup: %v %v", entries, err)
	}
}
