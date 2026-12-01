package database

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"taeu.kr/cohesion/internal/config"
)

func TestNewDB_ProductionDefaultCreatesDatabaseInStateRoot(t *testing.T) {
	stateRoot := t.TempDir()
	t.Setenv(config.ProductionStateRootEnv, stateRoot)

	config.SetConfig("production")

	db, err := NewDB()
	if err != nil {
		t.Fatalf("new db: %v", err)
	}
	t.Cleanup(func() {
		_ = db.Close()
	})

	expected := filepath.Join(stateRoot, "data", "cohesion.db")
	if _, err := os.Stat(expected); err != nil {
		t.Fatalf("expected db file at %q: %v", expected, err)
	}
}

func TestResolveSQLiteDBPath_ExpandsHomeShortcut(t *testing.T) {
	homeDir := t.TempDir()
	t.Setenv("HOME", homeDir)

	actual := resolveSQLiteDBPath("~/db/cohesion.db", "")
	expected := filepath.Join(homeDir, "db", "cohesion.db")
	if actual != expected {
		t.Fatalf("expected %q, got %q", expected, actual)
	}
}

func TestDatabaseCreationPreservesExistingParentMode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX directory mode")
	}
	parent := t.TempDir()
	if err := os.Chmod(parent, 0750); err != nil {
		t.Fatal(err)
	}
	if err := ensureDatabasePath(filepath.Join(parent, "app.db")); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(parent)
	if err != nil || info.Mode().Perm() != 0750 {
		t.Fatalf("parent mode changed: %v, %v", info, err)
	}
}
