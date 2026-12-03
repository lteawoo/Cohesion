// Package apiroute parses the space paths shared by routing and authorization.
package apiroute

import (
	"strconv"
	"strings"
)

type Space struct {
	ID         int64
	Resource   string
	FileAction string
}

func ParseSpace(path string) (Space, bool) {
	tail, ok := strings.CutPrefix(path, "/api/spaces/")
	if !ok {
		return Space{}, false
	}
	parts := strings.Split(tail, "/")
	id, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil || id <= 0 {
		return Space{}, false
	}
	route := Space{ID: id}
	switch len(parts) {
	case 1:
		return route, true
	case 2:
		switch parts[1] {
		case "browse", "preview", "preview-status", "quota", "members", "jobs":
			route.Resource = parts[1]
			return route, true
		}
	case 3:
		if parts[1] == "jobs" && parts[2] == "retry" {
			route.Resource = "jobs/retry"
			return route, true
		}
		if parts[1] == "files" && parts[2] != "" {
			route.Resource, route.FileAction = "files", parts[2]
			return route, true
		}
	}
	return Space{}, false
}
