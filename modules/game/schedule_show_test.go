package game

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/gizmo-platform/gameday/modules"
	"github.com/gizmo-platform/gameday/modules/team"
)

func TestParseScheduleShow(t *testing.T) {
	for _, tc := range []struct {
		query string
		want  scheduleShow
	}{
		{"", scheduleShow{Name: true}},
		{"show=", scheduleShow{Name: true}},
		{"show=bogus", scheduleShow{Name: true}},
		{"show=number", scheduleShow{Number: true}},
		{"show=number,dn", scheduleShow{Number: true, DN: true}},
		{"show=number&show=dn", scheduleShow{Number: true, DN: true}},
		{"show=%20DN%20,Name,,junk", scheduleShow{Name: true, DN: true}},
		{"show=name,number,dn", scheduleShow{Name: true, Number: true, DN: true}},
	} {
		q, err := url.ParseQuery(tc.query)
		if err != nil {
			t.Fatalf("parse %q: %v", tc.query, err)
		}
		if got := parseScheduleShow(q); got != tc.want {
			t.Errorf("parseScheduleShow(%q) = %+v, want %+v", tc.query, got, tc.want)
		}
	}
}

func TestScheduleShowLabel(t *testing.T) {
	tm := team.Team{Number: 1234, Name: "Robo Rangers"}
	for _, tc := range []struct {
		show scheduleShow
		dn   int
		want string
	}{
		{scheduleShow{Name: true}, 3, "Robo Rangers"},
		{scheduleShow{Number: true}, 3, "1234"},
		{scheduleShow{Number: true, DN: true}, 3, "1234 · D3"},
		{scheduleShow{Name: true, Number: true, DN: true}, 3, "1234 · Robo Rangers · D3"},
		{scheduleShow{DN: true}, 2, "D2"},
		{scheduleShow{Number: true, DN: true}, 0, "1234"}, // no roster: DN left off
	} {
		if got := tc.show.label(tm, tc.dn); got != tc.want {
			t.Errorf("label(%+v, %d) = %q, want %q", tc.show, tc.dn, got, tc.want)
		}
	}
}

// TestScheduleGridShow verifies the grid composes its cells from
// ?show=, carries driver numbers from the rotation, and is unchanged
// without the parameter.
func TestScheduleGridShow(t *testing.T) {
	m, phase, teams := teamScheduleFixture(t, false, MatchStateScheduled)
	target := fmt.Sprintf("/ui/mod/game/schedule/phases/%d", phase.ID)
	withDriverRoster(t, stubRoster{rosters: map[uint][]modules.Driver{
		teams[1].ID: rosterOf(2, nil),
	}})

	// Default: names only, as before, with no legend.
	_, body, _ := routerReq(t, m, nil, http.MethodGet, target, "")
	assertContains(t, body, ">"+teams[0].Name+"</td>", `<div class="noprint">
      <form method="get" class="field is-grouped is-grouped-multiline is-align-items-center schedule-show">`)
	assertNotContains(t, body, "· D1<", "schedule-legend")

	// Numbers and driver numbers: team 2 drives #1 in match 1 and #2 in
	// match 2; team 1 has no roster, so just its number.
	_, body, _ = routerReq(t, m, nil, http.MethodGet, target+"?show=number,dn", "")
	assertContains(t, body,
		fmt.Sprintf(">%d · D1</td>", teams[1].Number),
		fmt.Sprintf(">%d · D2</td>", teams[1].Number),
		fmt.Sprintf(">%d</td>", teams[0].Number),
		"D1, D2, … = the roster number of the driver up for the match.",
		`value="number" checked`,
		`value="dn" checked`,
	)
	assertNotContains(t, body, ">"+teams[0].Name+"</td>", `value="name" checked`)

	// Fixed element order whatever the URL order.
	_, body, _ = routerReq(t, m, nil, http.MethodGet, target+"?show=dn&show=name&show=number", "")
	assertContains(t, body, fmt.Sprintf(">%d · %s · D1</td>", teams[1].Number, teams[1].Name))

	// The CSV follows the same choice.
	_, body, _ = routerReq(t, m, nil, http.MethodGet, target+"?format=csv&show=number", "")
	if !strings.Contains(body, fmt.Sprint(teams[0].Number)) || strings.Contains(body, teams[0].Name) {
		t.Errorf("csv with show=number = %q", body)
	}
}

// TestScheduleGridDNUnavailable verifies asking for DN without rosters
// says so instead of silently showing nothing.
func TestScheduleGridDNUnavailable(t *testing.T) {
	m, phase, teams := teamScheduleFixture(t, false, MatchStateScheduled)
	withDriverRoster(t, nil)
	_, body, _ := routerReq(t, m, nil, http.MethodGet, fmt.Sprintf("/ui/mod/game/schedule/phases/%d?show=name,dn", phase.ID), "")
	assertContains(t, body, "Driver numbers are not available", ">"+teams[0].Name+"</td>")
	assertNotContains(t, body, "schedule-legend")
}

// TestScheduleGridDNStableAsMatchesFinish verifies the completed-match
// filter on the active phase hides played matches without shifting the
// driver numbers of the matches still to come.
func TestScheduleGridDNStableAsMatchesFinish(t *testing.T) {
	m, phase, teams := teamScheduleFixture(t, true, MatchStateScheduled)
	if err := m.db.Model(&MatchPlacement{}).Where("phase_id = ? AND match = 1", phase.ID).Update("state", MatchStateComplete).Error; err != nil {
		t.Fatalf("complete match 1: %v", err)
	}
	withDriverRoster(t, stubRoster{rosters: map[uint][]modules.Driver{
		teams[1].ID: rosterOf(3, nil),
	}})

	_, body, _ := routerReq(t, m, nil, http.MethodGet, fmt.Sprintf("/ui/mod/game/schedule/phases/%d?show=number,dn", phase.ID), "")
	assertContains(t, body, fmt.Sprintf(">%d · D2</td>", teams[1].Number))
	assertNotContains(t, body, fmt.Sprintf(">%d · D1</td>", teams[1].Number))
}
