package servicemanager

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

type Native struct{}

const name = "Cohesion"
const serviceArg = "--cohesion-service"

func open(access uint32) (*mgr.Service, error) {
	h, e := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if e != nil {
		return nil, e
	}
	defer windows.CloseServiceHandle(h)
	p, _ := windows.UTF16PtrFromString(name)
	s, e := windows.OpenService(h, p, access)
	if e != nil {
		return nil, e
	}
	return &mgr.Service{Name: name, Handle: s}, nil
}

func (Native) Inspect(c context.Context) (Status, error) {
	s := unknown("scm")
	v, e := open(windows.SERVICE_QUERY_STATUS | windows.SERVICE_QUERY_CONFIG)
	if errors.Is(e, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
		return absent("scm"), nil
	}
	if e != nil {
		return s, e
	}
	defer v.Close()
	cfg, e := v.Config()
	if e != nil {
		return s, e
	}
	args, e := windows.DecomposeCommandLine(cfg.BinaryPathName)
	if e != nil || len(args) != 3 || args[1] != serviceArg {
		return s, ErrConflict
	}
	s.Registration = "registered"
	switch cfg.StartType {
	case mgr.StartAutomatic:
		s.AutoStart = "boot"
	case mgr.StartManual, mgr.StartDisabled:
		s.AutoStart = "disabled"
	}
	st, e := v.Query()
	if e != nil {
		return s, e
	}
	if st.ProcessId == uint32(os.Getpid()) {
		if check, err := open(windows.SERVICE_CHANGE_CONFIG); err == nil {
			check.Close()
			s.Capabilities = []string{"autostart"}
		}
	}
	switch st.State {
	case svc.Running:
		s.Runtime = "running"
	case svc.Stopped:
		s.Runtime = "stopped"
	default:
		s.Runtime = "transitioning"
	}
	if r, e := v.RecoveryActions(); e == nil {
		s.Recovery = "disabled"
		for _, a := range r {
			if a.Type == mgr.ServiceRestart {
				s.Recovery = "on-failure"
				break
			}
		}
	}
	return s, nil
}

func (Native) Apply(c context.Context, a string, o Options) error {
	if a == "install" {
		m, e := mgr.Connect()
		if e != nil {
			return e
		}
		defer m.Disconnect()
		if o.User != "" {
			return errors.New("grant NT SERVICE\\Cohesion access to the state and share directories; omit --user")
		}
		v, e := m.CreateService(name, o.Executable, mgr.Config{DisplayName: name, StartType: mgr.StartManual, ServiceStartName: `NT SERVICE\Cohesion`}, serviceArg, o.StateRoot)
		if e != nil {
			return e
		}
		defer v.Close()
		e = v.SetRecoveryActions([]mgr.RecoveryAction{{Type: mgr.ServiceRestart, Delay: 5 * time.Second}, {Type: mgr.ServiceRestart, Delay: 30 * time.Second}, {Type: mgr.NoAction}}, 3600)
		if e != nil {
			return errors.Join(e, v.Delete())
		}
		return nil
	}
	mask := uint32(windows.SERVICE_QUERY_STATUS)
	switch a {
	case "stop":
		mask |= windows.SERVICE_STOP
	case "start":
		mask |= windows.SERVICE_START
	case "restart":
		mask |= windows.SERVICE_START | windows.SERVICE_STOP
	case "uninstall":
		mask |= windows.SERVICE_STOP | windows.DELETE
	case "enable", "disable":
		mask |= windows.SERVICE_CHANGE_CONFIG
	}
	v, e := open(mask)
	if e != nil {
		return e
	}
	defer v.Close()
	if a == "enable" || a == "disable" {
		mode := uint32(mgr.StartManual)
		if a == "enable" {
			mode = mgr.StartAutomatic
		}
		return windows.ChangeServiceConfig(v.Handle, windows.SERVICE_NO_CHANGE, mode, windows.SERVICE_NO_CHANGE, nil, nil, nil, nil, nil, nil, nil)
	}
	if a != "start" {
		if _, e = v.Control(svc.Stop); e != nil && !errors.Is(e, windows.ERROR_SERVICE_NOT_ACTIVE) {
			return e
		}
		if e = wait(c, v, svc.Stopped); e != nil {
			return e
		}
	}
	if a == "uninstall" {
		return v.Delete()
	}
	if a == "start" || a == "restart" {
		if e = v.Start(); e != nil {
			return e
		}
		return wait(c, v, svc.Running)
	}
	return nil
}

func wait(c context.Context, v *mgr.Service, want svc.State) error {
	for {
		st, e := v.Query()
		if e != nil {
			return e
		}
		if st.State == want {
			return nil
		}
		if want == svc.Running && st.State == svc.Stopped {
			return fmt.Errorf("service startup failed (%d); check state directory permissions", st.Win32ExitCode)
		}
		select {
		case <-c.Done():
			return c.Err()
		case <-time.After(250 * time.Millisecond):
		}
	}
}

var ready = make(chan struct{}, 1)

func Ready() {
	select {
	case ready <- struct{}{}:
	default:
	}
}

type handler struct {
	run  func()
	stop chan struct{}
}

func (h handler) Execute(_ []string, in <-chan svc.ChangeRequest, out chan<- svc.Status) (bool, uint32) {
	out <- svc.Status{State: svc.StartPending}
	done := make(chan struct{})
	go func() { defer close(done); h.run() }()
	select {
	case <-ready:
	case <-done:
		return false, 1
	}
	running := svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown}
	out <- running
	for {
		select {
		case <-done:
			return false, 0
		case req := <-in:
			switch req.Cmd {
			case svc.Interrogate:
				out <- running
			case svc.Stop, svc.Shutdown:
				out <- svc.Status{State: svc.StopPending, WaitHint: 20000}
				select {
				case h.stop <- struct{}{}:
				case <-done:
					return false, 0
				}
				<-done
				return false, 0
			}
		}
	}
}

func ServiceMain(args []string, run func(), stop chan struct{}) (bool, error) {
	if len(args) == 0 || args[0] != serviceArg {
		return false, nil
	}
	if len(args) != 2 || !filepath.IsAbs(args[1]) || strings.TrimSpace(args[1]) == "" {
		return true, errors.New("invalid service state root")
	}
	os.Setenv("COHESION_STATE_ROOT", args[1])
	os.Setenv("COHESION_SERVICE_MANAGER", "scm")
	os.Setenv("COHESION_LAUNCH_MODE", "background")
	return true, svc.Run(name, handler{run, stop})
}

func Lock(root string) (func(), error) {
	f, e := os.OpenFile(filepath.Join(root, "cohesion.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if e != nil {
		return nil, e
	}
	if e = windows.LockFileEx(windows.Handle(f.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, &windows.Overlapped{}); e != nil {
		f.Close()
		return nil, e
	}
	return func() { f.Close() }, nil
}

func QueueRestart(context.Context) error { return ErrExternal }

func ManagedUpdate() bool { return os.Getenv("COHESION_SERVICE_MANAGER") == "scm" }
func PrepareUpdate() error {
	if len(os.Args) < 2 || os.Args[1] != serviceArg {
		return nil
	}
	s, e := open(windows.SERVICE_START | windows.SERVICE_STOP | windows.SERVICE_QUERY_STATUS | windows.SERVICE_QUERY_CONFIG)
	if e != nil {
		return e
	}
	return s.Close()
}
