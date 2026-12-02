package main

import (
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"taeu.kr/cohesion/internal/system"
)

// A copied test executable serves as the application to exercise the real
// handoff, readiness checks and previous-process restart without a release.
func TestHandoffFixtureServer(t *testing.T) {
	addr := os.Getenv("COHESION_TEST_HANDOFF_ADDR")
	if addr == "" {
		t.Skip("subprocess fixture")
	}
	if marker := os.Getenv("COHESION_TEST_EXIT_ONCE"); marker != "" {
		if err := os.Remove(marker); err == nil {
			os.Exit(23)
		}
	}
	if _, err := system.NewStatusStore().MarkServerReady("v2"); err != nil {
		t.Fatal(err)
	}
	server := &http.Server{Addr: addr, ReadHeaderTimeout: time.Second}
	server.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/stop" {
			go server.Close()
			return
		}
		_, _ = io.WriteString(w, `{"version":"v2"}`)
	})
	if err := server.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		t.Fatal(err)
	}
}

func TestUpdaterHandoff(t *testing.T) {
	childApp, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	payload, err := os.ReadFile(childApp)
	if err != nil {
		t.Fatal(err)
	}
	for _, situation := range []string{"upgrade", "invalid-executable", "replacement-exits", "missing-staged-file"} {
		t.Run(situation, func(t *testing.T) {
			dir := t.TempDir()
			listener, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			addr := listener.Addr().String()
			listener.Close()
			t.Setenv("COHESION_TEST_HANDOFF_ADDR", addr)
			t.Setenv("COHESION_SYSTEM_STATUS_PATH", filepath.Join(dir, "status.json"))
			previous := exec.Command(childApp, "-test.run=^$")
			if err := previous.Run(); err != nil {
				t.Fatal(err)
			}

			target := filepath.Join(dir, "cohesion.exe")
			staged := filepath.Join(dir, "new.exe")
			old, replacement := payload, []byte("invalid executable")
			if situation == "upgrade" {
				old, replacement = replacement, payload
			}
			if situation == "replacement-exits" {
				replacement = payload
				marker := filepath.Join(dir, "exit-once")
				if err := os.WriteFile(marker, nil, 0600); err != nil {
					t.Fatal(err)
				}
				t.Setenv("COHESION_TEST_EXIT_ONCE", marker)
			}
			if err := os.WriteFile(target, old, 0755); err != nil {
				t.Fatal(err)
			}
			if situation != "missing-staged-file" {
				if err := os.WriteFile(staged, replacement, 0755); err != nil {
					t.Fatal(err)
				}
			}
			argsFile := filepath.Join(dir, "args.json")
			if err := os.WriteFile(argsFile, []byte(`["-test.run=^TestHandoffFixtureServer$"]`), 0600); err != nil {
				t.Fatal(err)
			}
			client := http.Client{Timeout: time.Second}
			t.Cleanup(func() {
				resp, _ := client.Get("http://" + addr + "/stop")
				if resp != nil {
					resp.Body.Close()
				}
				// Windows retains the running image until the child exits.
				deadline := time.Now().Add(5 * time.Second)
				for {
					if err := os.Remove(target); err == nil || errors.Is(err, os.ErrNotExist) {
						break
					}
					if time.Now().After(deadline) {
						t.Error("fixture image still in use")
						break
					}
					time.Sleep(20 * time.Millisecond)
				}
			})
			args := updaterArgs{pid: previous.Process.Pid, target: target, replacement: staged, workdir: dir, argsFile: argsFile, healthURL: "http://" + addr + "/health", versionURL: "http://" + addr + "/version", targetVer: "v2", launchMode: system.LaunchModeBackground}
			err = run(args, filepath.Join(dir, "logs", "app.log"), newUpdaterLogger(io.Discard))
			status, readErr := system.NewStatusStore().Load()
			if readErr != nil {
				t.Fatal(readErr)
			}
			wantState := "succeeded"
			if situation != "upgrade" {
				wantState = "failed"
			}
			if (err == nil) != (situation == "upgrade") || status.State != wantState || status.RuntimeState != "healthy" {
				t.Fatalf("handoff result: err=%v state=%s runtime=%s", err, status.State, status.RuntimeState)
			}
			if err := probeHealthEndpoint(args.healthURL); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(target + ".bak"); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("unexpected backup: %v", err)
			}
		})
	}
}
