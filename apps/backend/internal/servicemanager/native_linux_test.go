package servicemanager

import (
	"strings"
	"testing"
)

func TestSystemdUnit(t *testing.T) {
	unit := renderUnit(Options{User: "storage", Executable: "/srv/100% data/cohesion", StateRoot: "/var/lib/path with spaces"})
	for _, line := range []string{"User=storage", `ExecStart="/srv/100%% data/cohesion"`, `Environment="COHESION_STATE_ROOT=/var/lib/path with spaces"`, "Restart=on-failure", "WantedBy=multi-user.target"} {
		if !strings.Contains(unit, line+"\n") {
			t.Fatal(line, unit)
		}
	}
}
