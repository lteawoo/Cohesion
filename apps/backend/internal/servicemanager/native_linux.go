package servicemanager

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"strconv"
	"strings"
	"syscall"
	"time"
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
		s.Capabilities = systemdCapabilities(c, command)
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

func systemdCapabilities(ctx context.Context, run func(context.Context, string, ...string) (string, error)) []string {
	actions := []string{}
	stat, err := os.ReadFile("/proc/self/stat")
	if err != nil {
		return actions
	}
	// 프로세스 이름에는 공백과 괄호가 올 수 있다. 마지막 괄호 뒤의 3번 필드부터 세어 22번 시작 시각을 읽는다.
	fields := strings.Fields(string(stat[bytes.LastIndexByte(stat, ')')+1:]))
	if len(fields) < 20 {
		return actions
	}
	subject := fmt.Sprintf("%d,%s,%d", os.Getpid(), fields[19], os.Getuid())
	probe, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	allowed := func(action string, details ...string) bool {
		args := []string{"--process", subject, "--action-id", action}
		_, err := run(probe, "/usr/bin/pkcheck", append(args, details...)...)
		return err == nil
	}
	// Some polkit versions reject detailed queries from unprivileged callers.
	// The opt-in action only controls visibility. systemd authorizes QueueRestart.
	const systemd = "org.freedesktop.systemd1."
	if allowed(systemd+"manage-units", "--detail", "unit", "cohesion.service", "--detail", "verb", "restart") ||
		allowed("kr.taeu.cohesion.restart") {
		actions = append(actions, "restart")
	}
	if allowed(systemd+"manage-unit-files") && allowed(systemd+"reload-daemon") {
		actions = append(actions, "autostart")
	}
	return actions
}

func accountAccessTest(u *user.User) (func(string, string) error, error) {
	uid, e := strconv.ParseUint(u.Uid, 10, 32)
	if e != nil {
		return nil, e
	}
	gid, e := strconv.ParseUint(u.Gid, 10, 32)
	if e != nil {
		return nil, e
	}
	ids, e := u.GroupIds()
	if e != nil {
		return nil, e
	}
	cred := &syscall.Credential{Uid: uint32(uid), Gid: uint32(gid)}
	for _, id := range ids {
		g, e := strconv.ParseUint(id, 10, 32)
		if e != nil {
			return nil, e
		}
		cred.Groups = append(cred.Groups, uint32(g))
	}
	return func(flag, path string) error {
		cmd := exec.Command("/bin/test", flag, path)
		cmd.SysProcAttr = &syscall.SysProcAttr{Credential: cred}
		return cmd.Run()
	}, nil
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
KillMode=mixed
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
