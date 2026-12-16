package servicemanager

import (
	"context"
	"errors"
	"fmt"
	"html"
	"os"
	"os/exec"
	"os/user"
	"strings"
)

const label = "kr.taeu.cohesion"
const target = "system/" + label
const plist = "/Library/LaunchDaemons/" + label + ".plist"
const header = "<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<!-- Managed by cohesion service install -->\n"

func launch(c context.Context, args ...string) (string, error) {
	return command(c, "/bin/launchctl", args...)
}

func accountAccessTest(u *user.User) (func(string, string) error, error) {
	// Let macOS resolve group membership. Passing more than 16 groups to
	// setgroups causes the child to fail before /bin/test can run.
	return func(flag, path string) error {
		cmd := exec.Command("/usr/bin/sudo", "-n", "-u", "#"+u.Uid, "--", "/bin/test", flag, path)
		cmd.Env = []string{"PATH=/usr/bin:/bin:/usr/sbin:/sbin", "LC_ALL=C"}
		return cmd.Run()
	}, nil
}

func renderPlist(o Options) string {
	return fmt.Sprintf(header+`<plist version="1.0"><dict>
<key>Label</key><string>%s</string>
<key>UserName</key><string>%s</string>
<key>ProgramArguments</key><array><string>%s</string></array>
<key>EnvironmentVariables</key><dict>
<key>COHESION_STATE_ROOT</key><string>%s</string>
<key>COHESION_SERVICE_MANAGER</key><string>launchd</string>
<key>COHESION_LAUNCH_MODE</key><string>background</string>
</dict>
<key>Disabled</key><true/>
<key>RunAtLoad</key><true/>
<key>KeepAlive</key><dict><key>SuccessfulExit</key><false/></dict>
<key>ThrottleInterval</key><integer>15</integer>
</dict></plist>
`, label, html.EscapeString(o.User), html.EscapeString(o.Executable), html.EscapeString(o.StateRoot))
}

func (Native) Inspect(c context.Context) (Status, error) {
	s := unknown("launchd")
	b, e := os.ReadFile(plist)
	if os.IsNotExist(e) {
		return absent("launchd"), nil
	}
	if e != nil {
		return s, e
	}
	if !strings.HasPrefix(string(b), header) {
		return s, ErrConflict
	}
	s.Registration = "registered"
	s.Recovery = "on-failure"
	out, e := launch(c, "print-disabled", "system")
	if e != nil {
		return s, e
	}
	s.AutoStart = "disabled"
	if strings.Contains(out, "\""+label+"\" => enabled") {
		s.AutoStart = "boot"
	}
	out, e = launch(c, "print", target)
	if e != nil && !strings.Contains(out, "Could not find service") {
		return s, e
	}
	s.Runtime = "stopped"
	if e == nil && strings.Contains(out, "state = running") {
		s.Runtime = "running"
	}
	return s, nil
}

func (Native) Apply(c context.Context, a string, o Options) error {
	switch a {
	case "install":
		if _, e := launch(c, "print", target); e == nil {
			return ErrConflict
		}
		if e := installFile(plist, renderPlist(o), o); e != nil {
			return e
		}
		_, e := launch(c, "disable", target)
		if e != nil {
			os.Remove(plist)
		}
		return e
	case "uninstall", "stop":
		if _, e := launch(c, "print", target); e == nil {
			if _, e = launch(c, "bootout", target); e != nil {
				return e
			}
		}
		if a == "uninstall" {
			if _, e := launch(c, "disable", target); e != nil {
				return e
			}
			return os.Remove(plist)
		}
		return nil
	case "enable", "disable":
		_, e := launch(c, a, target)
		return e
	case "start", "restart":
		if _, e := launch(c, "print", target); e == nil {
			if a == "restart" {
				if _, e = launch(c, "bootout", target); e != nil {
					return e
				}
			} else {
				_, e = launch(c, "kickstart", target)
				return e
			}
		}
		s, e := (Native{}).Inspect(c)
		if e != nil {
			return e
		}
		if s.AutoStart == "disabled" {
			if _, e = launch(c, "enable", target); e != nil {
				return e
			}
		}
		_, e = launch(c, "bootstrap", "system", plist)
		if s.AutoStart == "disabled" {
			_, restore := launch(c, "disable", target)
			return errors.Join(e, restore)
		}
		return e
	}
	return ErrExternal
}

func QueueRestart(context.Context) error { return ErrExternal }
