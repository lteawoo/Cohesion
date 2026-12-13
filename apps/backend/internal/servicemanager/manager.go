package servicemanager

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type Status struct {
	Manager      string   `json:"manager"`
	Registration string   `json:"registration"`
	Runtime      string   `json:"runtime"`
	AutoStart    string   `json:"autoStart"`
	Recovery     string   `json:"recovery"`
	Capabilities []string `json:"capabilities"`
}

func unknown(manager string) Status {
	return Status{manager, "unknown", "unknown", "unknown", "unknown", []string{}}
}

func absent(manager string) Status {
	return Status{manager, "absent", "stopped", "disabled", "disabled", []string{}}
}

type Options struct {
	Channel, User, StateRoot, Executable string
}
type Driver interface {
	Inspect(context.Context) (Status, error)
	Apply(context.Context, string, Options) error
}

var ErrExternal = errors.New("use the installation manager for this operation")
var ErrConflict = errors.New("another service registration exists; stop and remove it with its original manager first")
var ErrMissing = errors.New("service is not registered; run cohesion service install first")

func Run(ctx context.Context, d Driver, action string, o Options) (Status, error) {
	switch action {
	case "status", "install", "uninstall", "enable", "disable", "start", "stop", "restart":
	default:
		return Status{}, fmt.Errorf("unknown service command %q", action)
	}
	if o.Channel == "docker" || o.Channel == "homebrew" {
		s := unknown(o.Channel)
		if action != "status" {
			return s, ErrExternal
		}
		return s, nil
	}
	s, err := d.Inspect(ctx)
	if action == "status" || err != nil {
		return s, err
	}
	if action == "install" {
		if s.Registration != "absent" {
			return s, ErrConflict
		}
		if !filepath.IsAbs(o.StateRoot) || !filepath.IsAbs(o.Executable) || strings.ContainsAny(o.StateRoot+o.Executable+o.User, "\r\n\x00") {
			return s, errors.New("provide an absolute --state-root and executable path")
		}
		if info, e := os.Stat(o.StateRoot); e != nil || !info.IsDir() {
			return s, errors.New("create --state-root first and grant the service account access")
		}
	} else if s.Registration == "absent" {
		if action == "uninstall" {
			return s, nil
		}
		return s, ErrMissing
	} else if s.Registration != "registered" {
		return s, ErrConflict
	}
	if action == "stop" && s.Runtime == "stopped" || action == "start" && s.Runtime == "running" || action == "enable" && s.AutoStart == "boot" || action == "disable" && s.AutoStart == "disabled" {
		return s, nil
	}
	if err = d.Apply(ctx, action, o); err != nil {
		return s, err
	}
	return d.Inspect(ctx)
}
