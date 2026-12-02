package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResolveProductionHomeDirForOS_LinuxServiceChannels(t *testing.T) {
	for _, channel := range []string{" SyStEmD ", " PACKAGE\t"} {
		t.Run(channel, func(t *testing.T) {
			t.Setenv(InstallChannelEnv, channel)
			if got, err := resolveProductionHomeDirForOS("linux"); err != nil || got != "/var/lib/cohesion" {
				t.Fatalf("production home = %q, %v; want /var/lib/cohesion", got, err)
			}
		})
	}
}

func TestResolveLinuxProductionHomeDir(t *testing.T) {
	home := t.TempDir()
	existingSystemRoot := t.TempDir()
	missingSystemRoot := filepath.Join(t.TempDir(), "missing")
	userState := filepath.Join(home, ".cohesion")
	for _, tc := range []struct {
		name, channel, home, systemRoot, want string
		euid                                  int
	}{
		{"default", "", home, existingSystemRoot, userState, 1000},
		{"direct", "direct", home, existingSystemRoot, userState, 1000},
		{"homebrew", "homebrew", home, existingSystemRoot, userState, 1000},
		{"unknown", "unknown", home, existingSystemRoot, userState, 1000},
		{"home unavailable", "", "", missingSystemRoot, missingSystemRoot, 1000},
		{"root with system state", "direct", home, existingSystemRoot, existingSystemRoot, 0},
		{"root without system state", "direct", home, missingSystemRoot, userState, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(InstallChannelEnv, tc.channel)
			t.Setenv("HOME", tc.home)
			t.Setenv("USERPROFILE", tc.home)
			if got := resolveLinuxProductionHomeDir(tc.euid, tc.systemRoot); got != tc.want {
				t.Fatalf("production home = %q; want %q", got, tc.want)
			}
		})
	}
}

func TestResolveProductionHomeDirForOS_UsesUserHomeOutsideLinux(t *testing.T) {
	homeDir := t.TempDir()
	t.Setenv("HOME", homeDir)
	t.Setenv("USERPROFILE", homeDir)
	t.Setenv(InstallChannelEnv, "systemd")

	appDir, err := resolveProductionHomeDirForOS("darwin")
	if err != nil {
		t.Fatalf("resolve production home dir for darwin: %v", err)
	}

	expected := filepath.Join(homeDir, ".cohesion")
	if appDir != expected {
		t.Fatalf("expected %q, got %q", expected, appDir)
	}
}

func TestResolveProductionHomeDir_UsesStateRootOverride(t *testing.T) {
	stateRoot := t.TempDir()
	t.Setenv(ProductionStateRootEnv, stateRoot)
	t.Setenv(InstallChannelEnv, "package")

	appDir, err := ResolveProductionHomeDir()
	if err != nil {
		t.Fatalf("resolve production home dir: %v", err)
	}

	if appDir != stateRoot {
		t.Fatalf("expected %q, got %q", stateRoot, appDir)
	}
}

func TestEnsureProductionHomeDir_UsesStateRootOverride(t *testing.T) {
	stateRoot := filepath.Join(t.TempDir(), ".cohesion")
	t.Setenv(ProductionStateRootEnv, stateRoot)

	appDir, err := EnsureProductionHomeDir()
	if err != nil {
		t.Fatalf("ensure production home dir: %v", err)
	}

	if appDir != stateRoot {
		t.Fatalf("expected %q, got %q", stateRoot, appDir)
	}
	if info, err := os.Stat(appDir); err != nil {
		t.Fatalf("stat production home dir: %v", err)
	} else if !info.IsDir() {
		t.Fatalf("expected %q to be a directory", appDir)
	}
}

func TestExpandHomePath(t *testing.T) {
	homeDir := t.TempDir()
	t.Setenv("HOME", homeDir)
	t.Setenv("USERPROFILE", homeDir)

	expanded, ok := ExpandHomePath("~/cohesion/config.yaml")
	if !ok {
		t.Fatal("expected path to be expanded")
	}

	expected := filepath.Join(homeDir, "cohesion", "config.yaml")
	if expanded != expected {
		t.Fatalf("expected %q, got %q", expected, expanded)
	}
}
