package atomicfile

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPublishAfterExistingReaderCloses(t *testing.T) {
	path := filepath.Join(t.TempDir(), "status.json")
	if err := os.WriteFile(path, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	// os.Open does not grant FILE_SHARE_DELETE on Windows.
	reader, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	released := make(chan struct{})
	time.AfterFunc(80*time.Millisecond, func() { reader.Close(); close(released) })
	err = Write(path, []byte("new"), 0600)
	<-released
	if err != nil {
		t.Fatal(err)
	}
	value, err := os.ReadFile(path)
	if err != nil || string(value) != "new" {
		t.Fatalf("contents=%q err=%v", value, err)
	}
}
