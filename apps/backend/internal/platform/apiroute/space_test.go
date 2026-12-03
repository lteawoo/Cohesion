package apiroute

import "testing"

func TestSpaceRouteGrammar(t *testing.T) {
	for _, tc := range []struct {
		path  string
		route Space
		ok    bool
	}{
		{"/api/spaces/10", Space{ID: 10}, true},
		{"/api/spaces/10/browse", Space{ID: 10, Resource: "browse"}, true},
		{"/api/spaces/10/preview", Space{ID: 10, Resource: "preview"}, true},
		{"/api/spaces/10/members", Space{ID: 10, Resource: "members"}, true},
		{"/api/spaces/10/files/archive-downloads", Space{ID: 10, Resource: "files", FileAction: "archive-downloads"}, true},
		{"/api/spaces/10/jobs", Space{ID: 10, Resource: "jobs"}, true},
		{"/api/spaces/10/jobs/retry", Space{ID: 10, Resource: "jobs/retry"}, true},
		{"/api/spaces/10/jobs/unknown", Space{}, false},
		{"/api/spaces/10/unknown", Space{}, false},
		{"/api/spaces/10/members/extra", Space{}, false},
		{"/api/spaces/10/files/", Space{}, false},
		{"/api/spaces/0", Space{}, false},
	} {
		if got, ok := ParseSpace(tc.path); got != tc.route || ok != tc.ok {
			t.Errorf("ParseSpace(%q) = %+v, %v", tc.path, got, ok)
		}
	}
}
