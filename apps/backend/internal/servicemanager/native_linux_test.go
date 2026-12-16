package servicemanager

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"
)

func TestSystemdUnit(t *testing.T) {
	unit := renderUnit(Options{User: "storage", Executable: "/srv/100% data/cohesion", StateRoot: "/var/lib/path with spaces"})
	for _, line := range []string{"User=storage", `ExecStart="/srv/100%% data/cohesion"`, `Environment="COHESION_STATE_ROOT=/var/lib/path with spaces"`, "Restart=on-failure", "KillMode=mixed", "WantedBy=multi-user.target"} {
		if !strings.Contains(unit, line+"\n") {
			t.Fatal(line, unit)
		}
	}
}

func TestSystemdCapabilities(t *testing.T) {
	for _, tc := range []struct {
		name         string
		grants, want []string
	}{
		{"denied", nil, []string{}},
		{"dedicated restart", []string{"kr.taeu.cohesion.restart"}, []string{"restart"}},
		{"restart only", []string{"manage-units"}, []string{"restart"}},
		{"cannot reload", []string{"manage-unit-files"}, []string{}},
		{"autostart only", []string{"manage-unit-files", "reload-daemon"}, []string{"autostart"}},
		{"both", []string{"manage-units", "manage-unit-files", "reload-daemon"}, []string{"restart", "autostart"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			check := func(ctx context.Context, path string, args ...string) (string, error) {
				if path != "/usr/bin/pkcheck" || len(args) < 4 || args[0] != "--process" || strings.Count(args[1], ",") != 2 || args[2] != "--action-id" || slices.Contains(args, "--allow-user-interaction") {
					t.Fatalf("unexpected probe %s %v", path, args)
				}
				action := strings.TrimPrefix(args[3], "org.freedesktop.systemd1.")
				if args[3] == "kr.taeu.cohesion.restart" && len(args) != 4 {
					t.Fatal(args)
				}
				if action == "manage-units" && !slices.Equal(args[4:], []string{"--detail", "unit", "cohesion.service", "--detail", "verb", "restart"}) {
					t.Fatal(args)
				}
				if slices.Contains(tc.grants, action) {
					return "", nil
				}
				return "", os.ErrPermission
			}
			got := systemdCapabilities(t.Context(), check)
			if got == nil || !slices.Equal(got, tc.want) {
				t.Fatalf("got %v want %v", got, tc.want)
			}
		})
	}
}
