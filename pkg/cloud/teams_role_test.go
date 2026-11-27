package cloud

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestGetContestRosterRoleRoundTrip verifies the roster wire decodes
// the optional role field, and that a payload from an old cloud (no
// role key at all) decodes to the empty role instead of failing.
func TestGetContestRosterRoleRoundTrip(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/ui/mod/contest/cloud/contests/7/roster" {
			t.Errorf("path = %q, want /ui/mod/contest/cloud/contests/7/roster", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[{"number":1,"name":"Alpha","division":"Open","region":"North","role":"Exhibition"},{"number":2,"name":"Beta","division":"Open","region":"North"}]`))
	}))
	defer server.Close()

	c := New(WithBaseURL(server.URL))
	teams, err := c.GetContestRoster(context.Background(), 7)
	if err != nil {
		t.Fatalf("GetContestRoster: %v", err)
	}
	if len(teams) != 2 {
		t.Fatalf("len(teams) = %d, want 2", len(teams))
	}
	if teams[0].Number != 1 || teams[0].Role != "Exhibition" {
		t.Errorf("teams[0] = %+v, want Alpha with role Exhibition", teams[0])
	}
	if teams[1].Number != 2 || teams[1].Role != "" {
		t.Errorf("teams[1] = %+v, want Beta with empty role", teams[1])
	}
}
