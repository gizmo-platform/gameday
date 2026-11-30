package contest

import (
	"context"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/gizmo-platform/gameday/modules/team"
	"github.com/gizmo-platform/gameday/pkg/db"
)

// seedFilterRoster builds a contest whose roster spans two divisions, two
// regions and every kind of role: Standard, registered, and an
// unregistered role kept verbatim from an import. A team in the database
// but off the roster checks that the filter only ever narrows the roster.
func seedFilterRoster(t *testing.T, d *db.DB) (Contest, team.Division, team.Division, team.Region, team.Region) {
	t.Helper()
	north := seedRegion(t, d, "North")
	south := seedRegion(t, d, "South")
	open := team.Division{Name: "Filter Open"}
	rookie := team.Division{Name: "Filter Rookie"}
	for _, div := range []*team.Division{&open, &rookie} {
		if err := d.Create(div).Error; err != nil {
			t.Fatalf("create division: %v", err)
		}
	}
	c := createContest(t, d, "Spring Open", north.ID)

	rows := []struct {
		name   string
		number int
		div    uint
		region uint
		role   team.ParticipationRole
	}{
		{"Alpha Bots", 101, open.ID, north.ID, ""},
		{"Beta Gears", 102, open.ID, south.ID, team.RoleExhibition},
		{"Gamma Ray", 201, rookie.ID, north.ID, team.RoleNonAdvancing},
		{"Delta Force", 202, rookie.ID, south.ID, "Legacy"},
		{"Epsilon", 310, rookie.ID, north.ID, ""},
	}
	for _, r := range rows {
		tm := team.Team{Name: r.name, Number: r.number, DivisionID: r.div, RegionID: r.region}
		if err := d.Create(&tm).Error; err != nil {
			t.Fatalf("create team: %v", err)
		}
		if err := d.Create(&ContestRoster{ContestID: c.ID, TeamID: tm.ID, Role: r.role}).Error; err != nil {
			t.Fatalf("seed roster: %v", err)
		}
	}
	seedTeam(t, d, "Off Roster Alpha", 999, north.ID, false)
	return c, open, rookie, north, south
}

var rosterNumberRe = regexp.MustCompile(`<tr>\s*<td>(\d+)</td>`)

// rosterNumbers reads the team numbers listed on a roster page, in order.
func rosterNumbers(body string) []int {
	var out []int
	for _, m := range rosterNumberRe.FindAllStringSubmatch(body, -1) {
		n, _ := strconv.Atoi(m[1])
		out = append(out, n)
	}
	return out
}

// TestRosterFiltersForAnonymousVisitors covers every filter on the public
// roster page as a logged-out visitor sees it.
func TestRosterFiltersForAnonymousVisitors(t *testing.T) {
	m, d := newTestModule(t)
	c, open, rookie, north, south := seedFilterRoster(t, d)
	id := func(v uint) string { return strconv.FormatUint(uint64(v), 10) }

	tests := []struct {
		name  string
		query url.Values
		want  []int
	}{
		{"no filter", nil, []int{101, 102, 201, 202, 310}},
		{"name search ignores case", url.Values{"q": {"alpha"}}, []int{101}},
		{"number search", url.Values{"q": {"20"}}, []int{201, 202}},
		{"division", url.Values{"division_id": {id(rookie.ID)}}, []int{201, 202, 310}},
		{"region", url.Values{"region_id": {id(south.ID)}}, []int{102, 202}},
		{"standard role", url.Values{"role": {"Standard"}}, []int{101, 310}},
		{"registered role", url.Values{"role": {"Exhibition"}}, []int{102}},
		{"unregistered stored role", url.Values{"role": {"Legacy"}}, []int{202}},
		{"combined", url.Values{"division_id": {id(open.ID)}, "region_id": {id(north.ID)}}, []int{101}},
		{"no match", url.Values{"q": {"zzz"}}, nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			target := "/ui/mod/contest/" + id(c.ID) + "/roster"
			if tc.query != nil {
				target += "?" + tc.query.Encode()
			}
			code, body := routerReq(t, m, context.Background(), http.MethodGet, target, nil)
			if code != http.StatusOK {
				t.Fatalf("roster page = %d, want 200: %s", code, body)
			}
			if got := rosterNumbers(body); !slices.Equal(got, tc.want) {
				t.Errorf("roster numbers = %v, want %v", got, tc.want)
			}
			if tc.query != nil && !strings.Contains(body, "of 5 teams") {
				t.Errorf("filtered page does not say how many of the 5 teams are shown")
			}
			if tc.want == nil && !strings.Contains(body, "No teams on this roster match the filters.") {
				t.Errorf("no-match page missing its empty state")
			}
		})
	}
}

// TestRosterFilterControls checks the filter form a logged-out visitor
// gets: options come from the roster itself, the role select offers
// Standard, the registered roles and the stored unregistered one, and the
// submitted values stay selected.
func TestRosterFilterControls(t *testing.T) {
	m, d := newTestModule(t)
	c, _, rookie, _, south := seedFilterRoster(t, d)
	rookieID := strconv.FormatUint(uint64(rookie.ID), 10)
	southID := strconv.FormatUint(uint64(south.ID), 10)

	q := url.Values{"q": {"Gamma"}, "division_id": {rookieID}, "region_id": {southID}, "role": {"Legacy"}}
	code, body := routerReq(t, m, context.Background(), http.MethodGet,
		"/ui/mod/contest/"+strconv.FormatUint(uint64(c.ID), 10)+"/roster?"+q.Encode(), nil)
	if code != http.StatusOK {
		t.Fatalf("roster page = %d, want 200: %s", code, body)
	}
	for _, want := range []string{
		`name="q" value="Gamma"`,
		`<option value="` + rookieID + `" selected>Filter Rookie</option>`,
		`Filter Open</option>`,
		`<option value="` + southID + `" selected>South</option>`,
		`<option value="">All roles</option>`,
		`<option value="Standard">Standard</option>`,
		`<option value="Exhibition">Exhibition</option>`,
		`<option value="NonAdvancing">NonAdvancing</option>`,
		`<option value="Legacy" selected>Legacy</option>`,
		"Clear filters",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("roster filter form missing %s", want)
		}
	}
	// Divisions come from the roster; the seeded-but-unused Open
	// division a fresh database starts with is not offered.
	if strings.Contains(body, ">Open</option>") {
		t.Error("division select offers a division no roster team is in")
	}
	// The unfiltered page shows a plain count and no clear link.
	_, plain := routerReq(t, m, context.Background(), http.MethodGet,
		"/ui/mod/contest/"+strconv.FormatUint(uint64(c.ID), 10)+"/roster", nil)
	if !strings.Contains(plain, "5 teams") || strings.Contains(plain, "Clear filters") {
		t.Error("unfiltered roster page should show the plain count and no clear link")
	}
}

// TestRosterFilterKeepsAdminControls checks that an admin filtering the
// roster still gets the per-row role and remove controls on the rows
// that remain.
func TestRosterFilterKeepsAdminControls(t *testing.T) {
	m, d := newTestModule(t)
	c, _, _, _, _ := seedFilterRoster(t, d)

	code, body := routerReq(t, m, adminContext(), http.MethodGet,
		"/ui/mod/contest/"+strconv.FormatUint(uint64(c.ID), 10)+"/roster?role=Exhibition", nil)
	if code != http.StatusOK {
		t.Fatalf("roster page = %d, want 200: %s", code, body)
	}
	if got := rosterNumbers(body); !slices.Equal(got, []int{102}) {
		t.Errorf("roster numbers = %v, want [102]", got)
	}
	for _, want := range []string{"roster_role", "/delete", "Start from Region"} {
		if !strings.Contains(body, want) {
			t.Errorf("filtered admin roster page missing %q", want)
		}
	}
}
