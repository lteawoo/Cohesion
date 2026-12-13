package servicemanager

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

func TrackLaunch(root string, now time.Time) (func(), error) {
	path := filepath.Join(root, ".launchd-attempts")
	b, e := os.ReadFile(path)
	if e != nil && !os.IsNotExist(e) {
		return nil, e
	}
	var attempts []string
	for _, value := range strings.Fields(string(b)) {
		ts, e := strconv.ParseInt(value, 10, 64)
		if e == nil && now.Unix() >= ts && now.Unix()-ts < 120 {
			attempts = append(attempts, value)
		}
	}
	if len(attempts) >= 4 {
		return nil, errors.New("too many failed starts; check logs and start again after two minutes")
	}
	attempts = append(attempts, strconv.FormatInt(now.Unix(), 10))
	tmp, e := os.CreateTemp(root, ".startup-*")
	if e != nil {
		return nil, e
	}
	defer os.Remove(tmp.Name())
	_, e = tmp.WriteString(strings.Join(attempts, " "))
	if e = errors.Join(e, tmp.Close()); e != nil {
		return nil, e
	}
	if e = os.Rename(tmp.Name(), path); e != nil {
		return nil, e
	}
	return func() { os.Remove(path) }, nil
}
