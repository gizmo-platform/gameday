package game

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/gizmo-platform/gameday/modules/team"
)

func TestBuildTeamSchedules(t *testing.T) {
	alpha := team.Team{ID: 1, Number: 101, Name: "Alpha"}
	beta := team.Team{ID: 2, Number: 102, Name: "Beta"}
	gamma := team.Team{ID: 3, Number: 103, Name: "Gamma"}
	delta := team.Team{ID: 4, Number: 104, Name: "Delta"}

	// Inserted out of order: match 2 before match 1.
	blocks := buildTeamSchedules([]scheduleSlot{
		{Round: 0, Match: 2, FieldID: 1, PositionID: 2, FieldName: "Field 1", PositionName: "blue", Team: beta, State: MatchStateScheduled},
		{Round: 0, Match: 1, FieldID: 1, PositionID: 1, FieldName: "Field 1", PositionName: "red", Team: alpha, State: MatchStateScheduled},
		{Round: 1, Match: 3, FieldID: 2, PositionID: 1, FieldName: "Field 2", PositionName: "red", Team: gamma, State: MatchStateComplete},
		{Round: 0, Match: 1, FieldID: 1, PositionID: 2, FieldName: "Field 1", PositionName: "blue", Team: beta, State: MatchStateScheduled},
		// Delta plays match 1 too, but on another field.
		{Round: 0, Match: 1, FieldID: 2, PositionID: 1, FieldName: "Field 2", PositionName: "red", Team: delta, State: MatchStateScheduled},
	})

	if len(blocks) != 4 {
		t.Fatalf("blocks = %d, want 4: %+v", len(blocks), blocks)
	}
	if blocks[0].Team.Number != 101 || blocks[1].Team.Number != 102 || blocks[2].Team.Number != 103 {
		t.Errorf("blocks not sorted by team number: %d, %d, %d", blocks[0].Team.Number, blocks[1].Team.Number, blocks[2].Team.Number)
	}

	// Alpha plays match 1 only, with Beta on the field; Delta plays the
	// same match number on Field 2 and is not listed.
	if len(blocks[0].Rows) != 1 {
		t.Fatalf("Alpha rows = %d, want 1: %+v", len(blocks[0].Rows), blocks[0].Rows)
	}
	row := blocks[0].Rows[0]
	if row.Round != 1 || row.Match != 1 || row.FieldName != "Field 1" || row.Position != "red" {
		t.Errorf("Alpha row = %+v, want round 1 match 1 Field 1 red", row)
	}
	if strings.Join(row.Others, ",") != "Beta" {
		t.Errorf("Alpha others = %v, want [Beta]", row.Others)
	}

	// Beta plays both matches, rows in match order, never itself.
	if len(blocks[1].Rows) != 2 {
		t.Fatalf("Beta rows = %d, want 2: %+v", len(blocks[1].Rows), blocks[1].Rows)
	}
	if blocks[1].Rows[0].Match != 1 || blocks[1].Rows[1].Match != 2 {
		t.Errorf("Beta rows out of order: %d, %d", blocks[1].Rows[0].Match, blocks[1].Rows[1].Match)
	}
	if strings.Join(blocks[1].Rows[0].Others, ",") != "Alpha" || len(blocks[1].Rows[1].Others) != 0 {
		t.Errorf("Beta others = %v / %v, want Alpha then none", blocks[1].Rows[0].Others, blocks[1].Rows[1].Others)
	}

	// Gamma is alone in match 3: one row, no others, one-based round.
	if len(blocks[2].Rows) != 1 || blocks[2].Rows[0].Others != nil {
		t.Errorf("Gamma rows = %+v, want one row with no others", blocks[2].Rows)
	}
	if blocks[2].Rows[0].Round != 2 {
		t.Errorf("Gamma round = %d, want 2 (one-based)", blocks[2].Rows[0].Round)
	}

	// Delta is alone on Field 2 in match 1: Alpha and Beta are on Field 1.
	if len(blocks[3].Rows) != 1 || blocks[3].Rows[0].Others != nil {
		t.Errorf("Delta rows = %+v, want one row with no others", blocks[3].Rows)
	}
}

// teamScheduleFixture seeds an onsite phase where team 0 plays match 1
// with team 1, and team 1 plays match 2 with team 2.  Match 2 carries
// the given state on both of its placements.
func teamScheduleFixture(t *testing.T, active bool, state MatchState) (*Module, GamePhase, []team.Team) {
	t.Helper()

	m, d := newTestModule(t)
	teams := seedTeams(t, d, 3)
	red := seedFieldPosition(t, d, "red")
	blue := seedFieldPosition(t, d, "blue")

	phase := GamePhase{Name: "seeding", Active: active}
	if err := d.Create(&phase).Error; err != nil {
		t.Fatalf("create phase: %v", err)
	}
	for _, mp := range []MatchPlacement{
		{Round: 0, Match: 1, TeamID: teams[0].ID, PositionID: red.ID},
		{Round: 0, Match: 1, TeamID: teams[1].ID, PositionID: blue.ID},
		{Round: 0, Match: 2, TeamID: teams[1].ID, PositionID: red.ID, State: state},
		{Round: 0, Match: 2, TeamID: teams[2].ID, PositionID: blue.ID, State: state},
	} {
		mp.PhaseID, mp.FieldID = phase.ID, 1
		if err := d.Create(&mp).Error; err != nil {
			t.Fatalf("create placement: %v", err)
		}
	}
	return m, phase, teams
}

// blockSegments splits a rendered team schedules page at the block
// markers: the segment at index i+1 holds the i-th team's sheet.
func blockSegments(t *testing.T, body string) []string {
	t.Helper()
	segs := strings.Split(body, "schedule-team-block")
	if len(segs) < 2 {
		t.Fatalf("no team schedule blocks in body")
	}
	return segs
}

// TestTeamSchedulesPage verifies the combined page renders one sheet
// per team, sorted by team number, with each team's own matches and
// its field/position data, and that it prints portrait.
func TestTeamSchedulesPage(t *testing.T) {
	m, phase, teams := teamScheduleFixture(t, false, MatchStateScheduled)

	code, body, _ := routerReq(t, m, nil, http.MethodGet, fmt.Sprintf("/ui/mod/game/schedule/phases/%d/teams", phase.ID), "")
	if code != http.StatusOK {
		t.Fatalf("team schedules (anonymous) = %d, want 200: %s", code, body)
	}

	segs := blockSegments(t, body)
	if len(segs) != 4 { // one per team
		t.Fatalf("%d blocks, want 3", len(segs)-1)
	}
	assertContains(t, body,
		`class="box gameday-schedule"`,
		fmt.Sprintf("Team 1 (%d)", teams[0].Number),
		fmt.Sprintf("Team 2 (%d)", teams[1].Number),
		fmt.Sprintf("Team 3 (%d)", teams[2].Number),
		`class="buttons noprint"`,
		"Print All",
		`href="/ui/mod/game/schedule"`,
	)
	// Sheets follow team number order.
	if !(strings.Index(body, fmt.Sprintf("Team 1 (%d)", teams[0].Number)) <
		strings.Index(body, fmt.Sprintf("Team 2 (%d)", teams[1].Number)) &&
		strings.Index(body, fmt.Sprintf("Team 2 (%d)", teams[1].Number)) <
			strings.Index(body, fmt.Sprintf("Team 3 (%d)", teams[2].Number))) {
		t.Error("team sheets are not in team number order")
	}
	// Team 1 plays match 1 with team 2 and never plays team 3; team 3
	// plays match 2 with team 2 and never plays team 1.
	if !strings.Contains(segs[1], teams[1].Name) || strings.Contains(segs[1], teams[2].Name) {
		t.Errorf("team 1 sheet shows the wrong opponents: %s", segs[1])
	}
	if !strings.Contains(segs[3], teams[1].Name) || strings.Contains(segs[3], teams[0].Name) {
		t.Errorf("team 3 sheet shows the wrong opponents: %s", segs[3])
	}
	// Field and position names come through from the placements, the
	// position capitalized as in every other view, both in the columns
	// the print rules keep narrow.
	assertContains(t, segs[1],
		`<td class="schedule-team-meta">Field 1</td>`,
		`<td class="schedule-team-meta">Red</td>`,
	)

	// Every sheet names the phase it belongs to: the printed sheets are
	// handed out one per team and travel alone.
	for i := 1; i < len(segs); i++ {
		if !strings.Contains(segs[i], "schedule-sheet-context") || !strings.Contains(segs[i], "Seeding schedule") {
			t.Errorf("team sheet %d carries no phase: %s", i, segs[i])
		}
	}

	// Every sheet stays portrait: the landscape class is never applied.
	assertNotContains(t, body, "schedule-wide")
}

// TestTeamSchedulesPrintHooks verifies the markup the print rules key on:
// only the sheets after the first ask for a page break (the first sheet
// shares its page with the heading), and the table and its columns carry
// the classes that keep the sheet columns at arm's width and hand the rest
// of the page to Playing With.
func TestTeamSchedulesPrintHooks(t *testing.T) {
	m, phase, _ := teamScheduleFixture(t, false, MatchStateScheduled)

	_, body, _ := routerReq(t, m, nil, http.MethodGet, fmt.Sprintf("/ui/mod/game/schedule/phases/%d/teams", phase.ID), "")
	segs := blockSegments(t, body)
	if !strings.HasPrefix(segs[1], " schedule-sheet-first") {
		t.Errorf("first sheet has no first-sheet marker: %q", segs[1])
	}
	for i := 2; i < len(segs); i++ {
		if strings.Contains(segs[i], "schedule-sheet-first") {
			t.Errorf("sheet %d carries the first-sheet marker: %s", i, segs[i])
		}
	}
	assertContains(t, segs[1],
		`class="table schedule-table schedule-team-table"`,
		`<col class="schedule-team-meta" />`,
		`<col class="schedule-team-players" />`,
		`<th class="schedule-team-meta">Field</th>`,
	)
}

// TestTeamSchedulesFilter verifies ?team= (repeatable) narrows the
// sheets to the named teams, and that an unknown number says so
// without rendering any sheet.
func TestTeamSchedulesFilter(t *testing.T) {
	m, phase, teams := teamScheduleFixture(t, false, MatchStateScheduled)
	url := fmt.Sprintf("/ui/mod/game/schedule/phases/%d/teams?team=%d&team=%d", phase.ID, teams[0].Number, teams[2].Number)

	_, body, _ := routerReq(t, m, nil, http.MethodGet, url, "")
	segs := blockSegments(t, body)
	if len(segs) != 3 {
		t.Fatalf("%d blocks, want 2", len(segs)-1)
	}
	assertContains(t, body,
		fmt.Sprintf("Team 1 (%d)", teams[0].Number),
		fmt.Sprintf("Team 3 (%d)", teams[2].Number),
	)
	assertNotContains(t, body, fmt.Sprintf("Team 2 (%d)", teams[1].Number))

	_, body, _ = routerReq(t, m, nil, http.MethodGet, fmt.Sprintf("/ui/mod/game/schedule/phases/%d/teams?team=999999", phase.ID), "")
	assertContains(t, body, "No teams matched the given team numbers.")
	assertNotContains(t, body, "schedule-team-block")
}

// TestTeamSchedulesCompletedVisible verifies completed matches stay on
// the sheets even for the active phase: the handout is a complete
// reference, unlike the grid view which hides them.
func TestTeamSchedulesCompletedVisible(t *testing.T) {
	m, phase, teams := teamScheduleFixture(t, true, MatchStateComplete)

	_, body, _ := routerReq(t, m, nil, http.MethodGet, fmt.Sprintf("/ui/mod/game/schedule/phases/%d/teams", phase.ID), "")
	segs := blockSegments(t, body)
	if len(segs) != 4 {
		t.Fatalf("%d blocks, want 3 (completed matches must not drop a team)", len(segs)-1)
	}
	// Team 3 only ever appears in the completed match 2.
	if !strings.Contains(segs[3], "<td>2</td>") || !strings.Contains(segs[3], teams[1].Name) {
		t.Errorf("team 3 lost its completed match: %s", segs[3])
	}
}

// TestTeamSchedulesEmpty verifies a phase without placements renders
// the empty state rather than an error.
func TestTeamSchedulesEmpty(t *testing.T) {
	m, d := newTestModule(t)
	phase := GamePhase{Name: "seeding"}
	if err := d.Create(&phase).Error; err != nil {
		t.Fatalf("create phase: %v", err)
	}

	code, body, _ := routerReq(t, m, nil, http.MethodGet, fmt.Sprintf("/ui/mod/game/schedule/phases/%d/teams", phase.ID), "")
	if code != http.StatusOK {
		t.Fatalf("team schedules = %d, want 200: %s", code, body)
	}
	assertContains(t, body, "No matches scheduled for this phase yet.")
	assertNotContains(t, body, "schedule-team-block")
}
