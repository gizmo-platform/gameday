package contest

import (
	"context"
	"net/http"
	"net/url"
	"testing"

	"gorm.io/gorm"

	"github.com/gizmo-platform/gameday/modules/team"
	"github.com/gizmo-platform/gameday/pkg/cloud"
)

// TestSelectContestImportsRosterRoles verifies the participation
// roles authored on the cloud roster land on the onsite team rows
// during the selection-time roster import.
func TestSelectContestImportsRosterRoles(t *testing.T) {
	srv := fakeCloudServer(t, []cloud.ContestInfo{
		{ID: 7, Name: "Winter FFA", Region: "North"},
	}, map[uint][]cloud.TeamInfo{
		7: {
			{Number: 1, Name: "Alpha", Division: "Open", Region: "North", Role: "Exhibition"},
			{Number: 2, Name: "Beta", Division: "Open", Region: "North", Role: "NonAdvancing"},
			{Number: 3, Name: "Gamma", Division: "Open", Region: "North"},
		},
	})
	defer srv.Close()
	t.Setenv("GAMEDAY_CLOUD", srv.URL)

	m, d, _, _ := newOnsiteTestModule(t)

	form := url.Values{}
	form.Set("contest_id", "7")
	code, body := onsiteRouterReq(t, m, adminContext(), http.MethodPost, "/ui/mod/contest/", form)
	if code != http.StatusSeeOther {
		t.Fatalf("select = %d, want 303: %s", code, body)
	}

	want := map[int]team.ParticipationRole{
		1: team.RoleExhibition,
		2: team.RoleNonAdvancing,
		3: "",
	}
	for number, role := range want {
		got, err := gorm.G[team.Team](d.DB).Where(&team.Team{Number: number}).First(context.Background())
		if err != nil {
			t.Fatalf("fetch team %d: %v", number, err)
		}
		if got.Role != role {
			t.Errorf("team %d role = %q, want %q", number, got.Role, role)
		}
	}
}
