package contest

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"gorm.io/gorm"

	"github.com/gizmo-platform/gameday/modules/team"
	"github.com/gizmo-platform/gameday/pkg/cloud"
	"github.com/gizmo-platform/gameday/pkg/db"
)

func fetchRosterRow(t *testing.T, d *db.DB, contestID, teamID uint) ContestRoster {
	t.Helper()
	row, err := gorm.G[ContestRoster](d.DB).
		Where(&ContestRoster{ContestID: contestID, TeamID: teamID}).
		First(context.Background())
	if err != nil {
		t.Fatalf("fetch roster row contest %d team %d: %v", contestID, teamID, err)
	}
	return row
}

// roleForm builds a one-field roster role form payload.
func roleForm(value string) url.Values {
	form := url.Values{}
	form.Set("roster_role", value)
	return form
}

// TestRosterSetRoleRoundTrip covers the cloud roster's per-row role
// control: set, switch, clear via the Standard token, and refusal of
// an unknown token without disturbing the stored value.
func TestRosterSetRoleRoundTrip(t *testing.T) {
	m, d := newTestModule(t)
	north := seedRegion(t, d, "North")
	c := createContest(t, d, "Winter FFA", north.ID)
	alpha := seedTeam(t, d, "Alpha", 1, north.ID, false)
	if err := d.Create(&ContestRoster{ContestID: c.ID, TeamID: alpha.ID}).Error; err != nil {
		t.Fatalf("seed roster: %v", err)
	}

	target := "/ui/mod/contest/1/roster/" + strconv.FormatUint(uint64(alpha.ID), 10) + "/role"

	cases := []struct {
		value string
		want  team.ParticipationRole
	}{
		{"Exhibition", team.RoleExhibition},
		{"NonAdvancing", team.RoleNonAdvancing},
		{"Standard", ""},
		{"", ""},
	}
	for _, tc := range cases {
		code, body := routerReq(t, m, adminContext(), http.MethodPost, target, roleForm(tc.value))
		if code != http.StatusSeeOther {
			t.Fatalf("set role %q = %d, want 303: %s", tc.value, code, body)
		}
		if got := fetchRosterRow(t, d, c.ID, alpha.ID); got.Role != tc.want {
			t.Errorf("after set %q role = %q, want %q", tc.value, got.Role, tc.want)
		}
	}

	// An unknown token is refused and the stored role survives.
	if code, body := routerReq(t, m, adminContext(), http.MethodPost, target, roleForm("Exhibition")); code != http.StatusSeeOther {
		t.Fatalf("set Exhibition = %d, want 303: %s", code, body)
	}
	code, body := routerReq(t, m, adminContext(), http.MethodPost, target, roleForm("Bogus"))
	if code == http.StatusSeeOther {
		t.Errorf("set unknown role = 303, want refusal")
	}
	if !strings.Contains(body, "Bogus") {
		t.Errorf("refusal does not name the bad token: %s", body)
	}
	if got := fetchRosterRow(t, d, c.ID, alpha.ID); got.Role != team.RoleExhibition {
		t.Errorf("stored role = %q after refused write, want Exhibition", got.Role)
	}
}

// TestRosterSetRoleRequiresPermission verifies the route is guarded.
func TestRosterSetRoleRequiresPermission(t *testing.T) {
	m, d := newTestModule(t)
	north := seedRegion(t, d, "North")
	c := createContest(t, d, "Winter FFA", north.ID)
	alpha := seedTeam(t, d, "Alpha", 1, north.ID, false)
	if err := d.Create(&ContestRoster{ContestID: c.ID, TeamID: alpha.ID}).Error; err != nil {
		t.Fatalf("seed roster: %v", err)
	}

	target := "/ui/mod/contest/1/roster/" + strconv.FormatUint(uint64(alpha.ID), 10) + "/role"
	code, body := routerReq(t, m, context.Background(), http.MethodPost, target, roleForm("Exhibition"))
	if code != http.StatusUnauthorized {
		t.Fatalf("set role without permission = %d, want 401: %s", code, body)
	}
	if got := fetchRosterRow(t, d, c.ID, alpha.ID); got.Role != "" {
		t.Errorf("ungranted request wrote role %q", got.Role)
	}
}

// TestRosterSetRoleFrozen verifies a frozen contest refuses role
// edits like every other roster mutation.
func TestRosterSetRoleFrozen(t *testing.T) {
	m, d := newTestModule(t)
	north := seedRegion(t, d, "North")
	c := createContest(t, d, "Winter FFA", north.ID)
	alpha := seedTeam(t, d, "Alpha", 1, north.ID, false)
	if err := d.Create(&ContestRoster{ContestID: c.ID, TeamID: alpha.ID, Role: team.RoleExhibition}).Error; err != nil {
		t.Fatalf("seed roster: %v", err)
	}
	setContestFrozen(t, d, c.ID, true)

	target := "/ui/mod/contest/1/roster/" + strconv.FormatUint(uint64(alpha.ID), 10) + "/role"
	code, body := routerReq(t, m, adminContext(), http.MethodPost, target, roleForm("NonAdvancing"))
	if code == http.StatusSeeOther {
		t.Errorf("set role on a frozen contest = 303, want refusal")
	}
	if !strings.Contains(body, "frozen") {
		t.Errorf("refusal missing reason: %s", body)
	}
	if got := fetchRosterRow(t, d, c.ID, alpha.ID); got.Role != team.RoleExhibition {
		t.Errorf("frozen contest role changed to %q", got.Role)
	}
}

// TestRosterSetRoleTeamNotOnRoster verifies setting a role for a team
// that is not on the contest's roster is refused.
func TestRosterSetRoleTeamNotOnRoster(t *testing.T) {
	m, d := newTestModule(t)
	north := seedRegion(t, d, "North")
	createContest(t, d, "Winter FFA", north.ID)
	outsider := seedTeam(t, d, "Outsider", 9, north.ID, false)

	target := "/ui/mod/contest/1/roster/" + strconv.FormatUint(uint64(outsider.ID), 10) + "/role"
	code, _ := routerReq(t, m, adminContext(), http.MethodPost, target, roleForm("Exhibition"))
	if code == http.StatusSeeOther {
		t.Errorf("set role for non-roster team = 303, want refusal")
	}
	var count int64
	if err := d.Model(&ContestRoster{}).Count(&count).Error; err != nil {
		t.Fatalf("count roster: %v", err)
	}
	if count != 0 {
		t.Errorf("set role created %d roster rows, want 0", count)
	}
}

// TestRosterAddWithRole verifies adding a team with a role stores it,
// that add defaults to Standard, that the add form offers the role
// vocabulary, and that an unknown token is refused.
func TestRosterAddWithRole(t *testing.T) {
	m, d := newTestModule(t)
	north := seedRegion(t, d, "North")
	c := createContest(t, d, "Winter FFA", north.ID)
	alpha := seedTeam(t, d, "Alpha", 1, north.ID, false)
	beta := seedTeam(t, d, "Beta", 2, north.ID, false)
	gamma := seedTeam(t, d, "Gamma", 3, north.ID, false)

	form := url.Values{}
	form.Set("roster_team", strconv.FormatUint(uint64(alpha.ID), 10))
	form.Set("roster_role", "Exhibition")
	code, body := routerReq(t, m, adminContext(), http.MethodPost, "/ui/mod/contest/1/roster/add", form)
	if code != http.StatusSeeOther {
		t.Fatalf("add with role = %d, want 303: %s", code, body)
	}
	if got := fetchRosterRow(t, d, c.ID, alpha.ID); got.Role != team.RoleExhibition {
		t.Errorf("added row role = %q, want Exhibition", got.Role)
	}

	form = url.Values{}
	form.Set("roster_team", strconv.FormatUint(uint64(beta.ID), 10))
	code, body = routerReq(t, m, adminContext(), http.MethodPost, "/ui/mod/contest/1/roster/add", form)
	if code != http.StatusSeeOther {
		t.Fatalf("add without role = %d, want 303: %s", code, body)
	}
	if got := fetchRosterRow(t, d, c.ID, beta.ID); got.Role != "" {
		t.Errorf("default role = %q, want empty (Standard)", got.Role)
	}

	form = url.Values{}
	form.Set("roster_team", strconv.FormatUint(uint64(gamma.ID), 10))
	form.Set("roster_role", "Bogus")
	code, body = routerReq(t, m, adminContext(), http.MethodPost, "/ui/mod/contest/1/roster/add", form)
	if code == http.StatusSeeOther {
		t.Errorf("add with unknown role = 303, want refusal")
	}
	var count int64
	if err := d.Model(&ContestRoster{}).Where("team_id = ?", gamma.ID).Count(&count).Error; err != nil {
		t.Fatalf("count roster: %v", err)
	}
	if count != 0 {
		t.Errorf("refused add stored %d rows, want 0: %s", count, body)
	}

	// The add form lists the registered roles and Standard.
	code, body = routerReq(t, m, adminContext(), http.MethodGet, "/ui/mod/contest/1/roster/add", nil)
	if code != http.StatusOK {
		t.Fatalf("add form = %d, want 200: %s", code, body)
	}
	for _, want := range []string{"roster_role", "Standard", "Exhibition", "NonAdvancing"} {
		if !strings.Contains(body, want) {
			t.Errorf("add form missing %q", want)
		}
	}
}

// TestRosterPageShowsRoleControls verifies the roster page renders
// the per-row select for admins and a read-only tag otherwise.
func TestRosterPageShowsRoleControls(t *testing.T) {
	m, d := newTestModule(t)
	north := seedRegion(t, d, "North")
	c := createContest(t, d, "Winter FFA", north.ID)
	alpha := seedTeam(t, d, "Alpha", 1, north.ID, false)
	if err := d.Create(&ContestRoster{ContestID: c.ID, TeamID: alpha.ID, Role: team.RoleExhibition}).Error; err != nil {
		t.Fatalf("seed roster: %v", err)
	}

	code, body := routerReq(t, m, adminContext(), http.MethodGet, "/ui/mod/contest/1/roster", nil)
	if code != http.StatusOK {
		t.Fatalf("roster page = %d, want 200: %s", code, body)
	}
	for _, want := range []string{"roster_role", `<option value="Exhibition" selected>`, "/role"} {
		if !strings.Contains(body, want) {
			t.Errorf("admin roster page missing %q", want)
		}
	}

	// A logged-out visitor sees the role as a tag, not a control.
	code, body = routerReq(t, m, context.Background(), http.MethodGet, "/ui/mod/contest/1/roster", nil)
	if code != http.StatusOK {
		t.Fatalf("roster page (anon) = %d, want 200: %s", code, body)
	}
	if strings.Contains(body, "roster_role") {
		t.Errorf("anon roster page renders an editable control: %s", body)
	}
	if !strings.Contains(body, `<span class="tag is-warning">Exhibition</span>`) {
		t.Errorf("anon roster page missing the role tag: %s", body)
	}
}

// TestCloudRosterEndpointCarriesRole verifies the public roster JSON
// exports the per-contest role, and that the omit-empty wire keeps
// Standard rows compatible with old clients.
func TestCloudRosterEndpointCarriesRole(t *testing.T) {
	m, d := newTestModule(t)
	north := seedRegion(t, d, "North")
	c := createContest(t, d, "Winter FFA", north.ID)
	alpha := seedTeam(t, d, "Alpha", 1, north.ID, false)
	beta := seedTeam(t, d, "Beta", 2, north.ID, false)
	if err := d.Create(&ContestRoster{ContestID: c.ID, TeamID: alpha.ID, Role: team.RoleExhibition}).Error; err != nil {
		t.Fatalf("seed roster: %v", err)
	}
	if err := d.Create(&ContestRoster{ContestID: c.ID, TeamID: beta.ID}).Error; err != nil {
		t.Fatalf("seed roster: %v", err)
	}

	code, body := routerReq(t, m, adminContext(), http.MethodGet, "/ui/mod/contest/cloud/contests/1/roster", nil)
	if code != http.StatusOK {
		t.Fatalf("cloud roster = %d, want 200: %s", code, body)
	}

	var got []cloud.TeamInfo
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatalf("unmarshal cloud roster: %v: %s", err, body)
	}
	if len(got) != 2 {
		t.Fatalf("len(roster) = %d, want 2: %s", len(got), body)
	}
	if got[0].Number != 1 || got[0].Role != "Exhibition" {
		t.Errorf("roster[0] = %+v, want team 1 with role Exhibition", got[0])
	}
	if got[1].Number != 2 || got[1].Role != "" {
		t.Errorf("roster[1] = %+v, want team 2 with empty role", got[1])
	}
	if strings.Contains(body, `"role":""`) {
		t.Errorf("wire carries an empty role key instead of omitting it: %s", body)
	}
}

// TestTeamInfoRoleWire guards the JSON wire tag itself: marshaled
// TeamInfo omits role when empty and round-trips it when set.
func TestTeamInfoRoleWire(t *testing.T) {
	data, err := json.Marshal(cloud.TeamInfo{Number: 1, Name: "A"})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if strings.Contains(string(data), "role") {
		t.Errorf("empty role not omitted: %s", data)
	}

	withRole, err := json.Marshal(cloud.TeamInfo{Number: 1, Name: "A", Role: "NonAdvancing"})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if !strings.Contains(string(withRole), `"role":"NonAdvancing"`) {
		t.Errorf("role missing from wire: %s", withRole)
	}
}
