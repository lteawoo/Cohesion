package servicemanager

import (
	"context"
	"errors"
	"testing"
)

type denied struct{}

func (denied) Inspect(context.Context) (Status, error)      { return absent("systemd"), nil }
func (denied) Apply(context.Context, string, Options) error { panic("unexpected mutation") }
func TestGuard(t *testing.T) {
	for _, channel := range []string{"docker", "homebrew"} {
		s, err := Run(t.Context(), denied{}, "status", Options{Channel: channel})
		if err != nil || s.Manager != channel || s.AutoStart != "unknown" {
			t.Fatal(s, err)
		}
		if _, err = Run(t.Context(), denied{}, "install", Options{Channel: channel}); !errors.Is(err, ErrExternal) {
			t.Fatal(err)
		}
	}
	if _, err := Run(t.Context(), denied{}, "start", Options{}); !errors.Is(err, ErrMissing) {
		t.Fatal(err)
	}
	if _, err := Run(t.Context(), denied{}, "install", Options{StateRoot: "relative"}); err == nil {
		t.Fatal("relative path accepted")
	}
	if _, err := Run(t.Context(), denied{}, "uninstall", Options{}); err != nil {
		t.Fatal(err)
	}
}

func TestSingleInstance(t *testing.T) {
	root := t.TempDir()
	release, err := Lock(root)
	if err != nil {
		t.Fatal(err)
	}
	if second, err := Lock(root); err == nil {
		second()
		t.Error("second instance acquired lock")
	}
	release()
	release, err = Lock(root)
	if err != nil {
		t.Fatal(err)
	}
	release()
}
