package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"time"

	"taeu.kr/cohesion/internal/config"
	sm "taeu.kr/cohesion/internal/servicemanager"
)

func serviceCommand(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: cohesion service install --state-root PATH [--user USER] | uninstall | status | start | stop | restart | enable | disable")
	}
	o := sm.Options{Channel: detectInstallChannel()}
	flags := flag.NewFlagSet("service", flag.ContinueOnError)
	if args[0] == "install" {
		flags.StringVar(&o.StateRoot, "state-root", "", "absolute path of existing state directory")
		flags.StringVar(&o.User, "user", "", "non-root service account (Unix)")
	}
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected argument %q", flags.Arg(0))
	}
	if goEnv != "production" && args[0] != "status" {
		return errors.New("use the production executable for service changes")
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	o.Executable = exe
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	s, err := sm.Run(ctx, sm.Native{}, args[0], o)
	if err != nil {
		return fmt.Errorf("service %s: %w", args[0], err)
	}
	return json.NewEncoder(os.Stdout).Encode(s)
}

func runLocked() {
	if goEnv == "production" {
		manager := os.Getenv("COHESION_SERVICE_MANAGER")
		if manager != "" {
			root := os.Getenv(config.ProductionStateRootEnv)
			if info, e := os.Stat(root); e != nil || !info.IsDir() {
				fmt.Fprintln(os.Stderr, "registered state directory unavailable")
				if manager == "launchd" {
					return
				}
				os.Exit(1)
			}
		}
		root, err := config.EnsureProductionHomeDir()
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		release, err := sm.Lock(root)
		if err != nil {
			fmt.Fprintln(os.Stderr, "check state access and stop other instances:", err)
			os.Exit(1)
		}
		defer release()
		if manager == "launchd" {
			cleanup, e := sm.TrackLaunch(root, time.Now())
			if e != nil {
				fmt.Fprintln(os.Stderr, e)
				return
			}
			defer cleanup()
		}
	}
	runServer()
}

func dispatchService() error {
	if len(os.Args) > 1 && os.Args[1] == "service" {
		return serviceCommand(os.Args[2:])
	}
	handled, err := sm.ServiceMain(os.Args[1:], runLocked, shutdownChan)
	if !handled && err == nil {
		runLocked()
	}
	return err
}
