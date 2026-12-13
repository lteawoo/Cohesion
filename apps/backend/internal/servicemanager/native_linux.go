package servicemanager

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
)

const unit = "/etc/systemd/system/cohesion.service"
const marker = "# Managed by cohesion service install\n"

func ctl(c context.Context, args ...string) (string, error) {
	return command(c, "/usr/bin/systemctl", append([]string{"--no-ask-password"}, args...)...)
}

func (Native) Inspect(c context.Context) (Status, error) {
	out, err := ctl(c, "show", "cohesion.service", "-p", "LoadState,ActiveState,UnitFileState,Restart,MainPID")
	s := unknown("systemd")
	if err != nil {
		return s, err
	}
	p := map[string]string{}
	for _, v := range strings.Split(out, "\n") {
		k, val, _ := strings.Cut(v, "=")
		p[k] = val
	}
	if p["LoadState"] == "not-found" {
		return absent(s.Manager), nil
	}
	if p["LoadState"] != "loaded" {
		return s, errors.New("check systemctl status cohesion.service")
	}
	s.Registration = "registered"
	if p["MainPID"] == fmt.Sprint(os.Getpid()) {
		s.Capabilities = []string{"restart", "autostart"}
	}
	switch p["ActiveState"] {
	case "active":
		s.Runtime = "running"
	case "failed", "inactive":
		s.Runtime = "stopped"
	default:
		s.Runtime = "transitioning"
	}
	switch p["UnitFileState"] {
	case "enabled":
		s.AutoStart = "boot"
	case "disabled":
		s.AutoStart = "disabled"
	}
	switch p["Restart"] {
	case "on-failure", "always":
		s.Recovery = p["Restart"]
	case "no":
		s.Recovery = "disabled"
	}
	return s, nil
}

func renderUnit(o Options) string {
	quote := func(v string) string { return strings.NewReplacer("%", "%%", "\\", "\\\\", "\"", "\\\"").Replace(v) }
	return fmt.Sprintf(marker+`[Unit]
Description=Cohesion
After=network-online.target
StartLimitIntervalSec=60
StartLimitBurst=4
[Service]
User=%s
Environment="COHESION_STATE_ROOT=%s"
Environment=COHESION_SERVICE_MANAGER=systemd
Environment=COHESION_LAUNCH_MODE=background
Environment=COHESION_INSTALL_CHANNEL=systemd
ExecStart="%s"
Restart=on-failure
RestartSec=3
[Install]
WantedBy=multi-user.target
`, o.User, quote(o.StateRoot), strings.ReplaceAll(quote(o.Executable), "$", "$$"))
}

func (Native) Apply(c context.Context, a string, o Options) error {
	switch a {
	case "install":
		if err := installFile(unit, renderUnit(o), o); err != nil {
			return err
		}
		_, err := ctl(c, "daemon-reload")
		if err != nil {
			os.Remove(unit)
		}
		return err
	case "uninstall":
		b, e := os.ReadFile(unit)
		if e != nil || !bytes.HasPrefix(b, []byte(marker)) {
			return ErrExternal
		}
		if _, e = ctl(c, "disable", "--now", "cohesion.service"); e != nil {
			return e
		}
		if e = os.Remove(unit); e != nil {
			return e
		}
		_, e = ctl(c, "daemon-reload")
		return e
	default:
		_, e := ctl(c, a, "cohesion.service")
		return e
	}
}

func QueueRestart(c context.Context) error {
	_, e := ctl(c, "--no-block", "restart", "cohesion.service")
	return e
}
