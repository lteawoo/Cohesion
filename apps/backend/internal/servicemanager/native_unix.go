//go:build linux || darwin

package servicemanager

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
)

type Native struct{}

func command(ctx context.Context, exe string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, exe, args...)
	cmd.Env = []string{"LC_ALL=C", "PATH=/usr/bin:/bin:/usr/sbin:/sbin", "SYSTEMD_ASK_PASSWORD_AGENT=0"}
	out, err := cmd.CombinedOutput()
	if err != nil {
		return string(out), fmt.Errorf("%s: %w: %s", exe, err, strings.TrimSpace(string(out)))
	}
	return string(out), nil
}

func installFile(path, body string, o Options) error {
	u, err := user.Lookup(o.User)
	if err != nil || u.Uid == "0" || strings.ContainsAny(o.User, " \t%/=\"") {
		return errors.New("specify a non-root service account with --user")
	}
	if os.Geteuid() != 0 {
		return errors.New("run service install with sudo")
	}
	uid, e := strconv.ParseUint(u.Uid, 10, 32)
	if e != nil {
		return e
	}
	gid, e := strconv.ParseUint(u.Gid, 10, 32)
	if e != nil {
		return e
	}
	ids, e := u.GroupIds()
	if e != nil {
		return e
	}
	cred := &syscall.Credential{Uid: uint32(uid), Gid: uint32(gid)}
	for _, id := range ids {
		g, e := strconv.ParseUint(id, 10, 32)
		if e != nil {
			return e
		}
		cred.Groups = append(cred.Groups, uint32(g))
	}
	for _, check := range [][]string{{"-x", o.Executable}, {"-x", o.StateRoot}, {"-w", o.StateRoot}, {"-r", o.StateRoot}} {
		cmd := exec.Command("/bin/test", check...)
		cmd.SysProcAttr = &syscall.SysProcAttr{Credential: cred}
		if e = cmd.Run(); e != nil {
			return fmt.Errorf("check %s access to %s: %w", o.User, check[1], e)
		}
	}
	for _, file := range []string{filepath.Join(u.HomeDir, ".config/systemd/user/homebrew.cohesion.service"), filepath.Join(u.HomeDir, "Library/LaunchAgents/homebrew.mxcl.cohesion.plist")} {
		if _, e := os.Stat(file); !os.IsNotExist(e) {
			return ErrConflict
		}
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".cohesion-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	if _, err = f.WriteString(body); err != nil {
		return err
	}
	if err = f.Chmod(0644); err != nil {
		return err
	}
	if err = f.Sync(); err != nil {
		return err
	}
	return os.Link(f.Name(), path)
}

func Lock(root string) (func(), error) {
	f, err := os.Open(root)
	if err != nil {
		return nil, err
	}
	if err = unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		f.Close()
		return nil, fmt.Errorf("cannot lock state directory: %w", err)
	}
	return func() { f.Close() }, nil
}

func ServiceMain(args []string, run func(), stop chan struct{}) (bool, error) { return false, nil }

func Ready() {}

func ManagedUpdate() bool  { return false }
func PrepareUpdate() error { return nil }
