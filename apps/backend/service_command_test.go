package main

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"testing"

	"taeu.kr/cohesion/internal/config"
	sm "taeu.kr/cohesion/internal/servicemanager"
)

func TestServiceStateConflict(t *testing.T) {
	if os.Getenv("COHESION_TEST_STATE_CONFLICT") == "1" {
		goEnv = "production"
		runLocked()
		return
	}
	dir := t.TempDir()
	unlock, err := sm.Lock(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	for _, manager := range []string{"", "launchd", "systemd"} {
		cmd := exec.Command(os.Args[0], "-test.run=^TestServiceStateConflict$")
		cmd.Env = append(os.Environ(), "COHESION_TEST_STATE_CONFLICT=1", config.ProductionStateRootEnv+"="+dir, "COHESION_SERVICE_MANAGER="+manager)
		out, e := cmd.CombinedOutput()
		var exit *exec.ExitError
		if !bytes.Contains(out, []byte("stop other instances")) {
			t.Fatalf("missing conflict message for %q: %s", manager, out)
		}
		if manager == "launchd" {
			if e != nil {
				t.Errorf("launchd would retry: %v", e)
			}
		} else if !errors.As(e, &exit) || exit.ExitCode() != 1 {
			t.Errorf("%q expected exit 1, got %v", manager, e)
		}
	}
}
