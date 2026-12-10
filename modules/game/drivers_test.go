package game

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"gorm.io/gorm"

	"github.com/gizmo-platform/gameday/modules"
	"github.com/gizmo-platform/gameday/pkg/db"
)

// stubRoster is a fixed driver roster provider: n drivers per team,
// with optional names by roster number.
type stubRoster struct {
	rosters map[uint][]modules.Driver
	anchors map[uint][]modules.RotationAnchor
	err     error
}

func (s stubRoster) TeamDrivers(context.Context) (map[uint][]modules.Driver, error) {
	return s.rosters, s.err
}

func (s stubRoster) RotationAnchors(context.Context) (map[uint][]modules.RotationAnchor, error) {
	return s.anchors, nil
}

// rosterOf builds a roster of n drivers; names maps a roster number to
// a supplied name, the rest falling back to "Driver #N".
func rosterOf(n int, names map[int]string) []modules.Driver {
	out := make([]modules.Driver, 0, n)
	for k := 1; k <= n; k++ {
		name := names[k]
		out = append(out, modules.Driver{
			Number: k,
			Name:   modules.DriverDisplayName(k, name),
			Named:  name != "",
		})
	}
	return out
}

// withDriverRoster registers a provider for the length of the test.
func withDriverRoster(t *testing.T, r modules.DriverRoster) {
	t.Helper()
	prev, _ := modules.GetDriverRoster()
	modules.RegisterDriverRoster(r)
	t.Cleanup(func() { modules.RegisterDriverRoster(prev) })
}

func createRolePhase(t *testing.T, d *db.DB, name string, role PhaseRole) GamePhase {
	t.Helper()
	phase := GamePhase{Name: name, Role: role}
	if err := d.Create(&phase).Error; err != nil {
		t.Fatalf("create phase %s: %v", name, err)
	}
	return phase
}

func createPlacements(t *testing.T, d *db.DB, phaseID, teamID uint, state MatchState, matches ...int) {
	t.Helper()
	for _, match := range matches {
		p := MatchPlacement{PhaseID: phaseID, TeamID: teamID, Match: match, FieldID: 1, State: state}
		if err := d.Create(&p).Error; err != nil {
			t.Fatalf("create placement: %v", err)
		}
	}
}

// TestDriverOffsets verifies the rotation carries across phases in
// phaseSequence order, counts every placement whatever its result,
// and ignores Exhibition phases and the candidate phase.
func TestDriverOffsets(t *testing.T) {
	m, d := newTestModule(t)
	teams := seedTeams(t, d, 2)
	a, b := teams[0].ID, teams[1].ID

	practice := createRolePhase(t, d, "practice", RoleExhibition)
	seeding := createRolePhase(t, d, "seeding", RoleSeeding)
	semis := createRolePhase(t, d, "semis", RoleSemifinal)

	createPlacements(t, d, practice.ID, a, MatchStateComplete, 1, 2)
	createPlacements(t, d, seeding.ID, a, MatchStateComplete, 1, 3)
	createPlacements(t, d, seeding.ID, a, MatchStateNoShow, 5)
	createPlacements(t, d, seeding.ID, b, MatchStateComplete, 2)
	createPlacements(t, d, CandidatePhase, a, MatchStateScheduled, 1, 2, 3, 4)
	createPlacements(t, d, semis.ID, a, MatchStateScheduled, 1)

	ctx := context.Background()

	got, err := m.driverOffsets(ctx, seeding)
	if err != nil {
		t.Fatalf("driverOffsets(seeding): %v", err)
	}
	if len(got) != 0 {
		t.Errorf("seeding offsets = %v, want none: practice matches do not advance the rotation", got)
	}

	got, err = m.driverOffsets(ctx, semis)
	if err != nil {
		t.Fatalf("driverOffsets(semis): %v", err)
	}
	if got[a] != 3 || got[b] != 1 {
		t.Errorf("semis offsets = %v, want team A 3 (no-show included, practice and candidate excluded) and team B 1", got)
	}

	withDriverRoster(t, stubRoster{rosters: map[uint][]modules.Driver{a: rosterOf(3, nil)}})
	if asg := m.driverAssignerFor(ctx, practice); asg == nil || asg.offsets[a] != 0 {
		t.Errorf("an Exhibition phase must run its own rotation from #1, got %+v", asg)
	}
	asg := m.driverAssignerFor(ctx, semis)
	if asg == nil {
		t.Fatal("expected an assigner for the semifinal")
	}
	// Team A drove three matches in seeding (#1, #2, #3), so its first
	// semifinal match wraps back to #1 and its second is #2.
	if d := asg.driver(a, 0); d == nil || d.Number != 1 {
		t.Errorf("team A semifinal match 1 driver = %+v, want #1", d)
	}
	if d := asg.driver(a, 1); d == nil || d.Number != 2 {
		t.Errorf("team A semifinal match 2 driver = %+v, want #2", d)
	}
	if d := asg.driver(b, 0); d != nil {
		t.Errorf("team B has no roster, got driver %+v", d)
	}
}

// TestDriverRotationCarriesAcrossPhases verifies a team's rotation
// picks up in the next phase exactly where the previous one left off:
// with five drivers, a team whose last Seeding match went to #3 sends
// #4 to its first Semifinal match, and the rotation keeps going into
// the Finals.  A Showcase (Exhibition) phase played first runs its own
// rotation from #1 and does not shift the competitive one.
func TestDriverRotationCarriesAcrossPhases(t *testing.T) {
	m, d := newTestModule(t)
	teams := seedTeams(t, d, 1)
	a := teams[0].ID

	showcase := createRolePhase(t, d, "showcase", RoleExhibition)
	seeding := createRolePhase(t, d, "seeding", RoleSeeding)
	semis := createRolePhase(t, d, "semis", RoleSemifinal)
	finals := createRolePhase(t, d, "finals", RoleFinal)

	createPlacements(t, d, showcase.ID, a, MatchStateComplete, 1, 4, 7)
	createPlacements(t, d, seeding.ID, a, MatchStateComplete, 2, 6, 9)
	createPlacements(t, d, semis.ID, a, MatchStateScheduled, 1, 3, 5)
	createPlacements(t, d, finals.ID, a, MatchStateScheduled, 1)

	withDriverRoster(t, stubRoster{rosters: map[uint][]modules.Driver{a: rosterOf(5, nil)}})
	ctx := context.Background()

	cases := []struct {
		phase GamePhase
		want  []int
	}{
		{showcase, []int{1, 2, 3}},
		{seeding, []int{1, 2, 3}},
		{semis, []int{4, 5, 1}},
		{finals, []int{2}},
	}
	for _, c := range cases {
		asg := m.driverAssignerFor(ctx, c.phase)
		if asg == nil {
			t.Fatalf("%s: expected an assigner", c.phase.Name)
		}
		for k, want := range c.want {
			if got := asg.driver(a, k); got == nil || got.Number != want {
				t.Errorf("%s match %d driver = %+v, want #%d", c.phase.Name, k+1, got, want)
			}
		}
	}
}

// TestExhibitionRotationIgnoresAnchors verifies a roster change made
// during the competitive rotation never reaches back into an Exhibition
// phase: its anchors are indexed in competitive placements, so the
// Showcase walks the current active roster from its first driver,
// while the competitive phase still follows the anchor.
func TestExhibitionRotationIgnoresAnchors(t *testing.T) {
	m, d := newTestModule(t)
	teams := seedTeams(t, d, 1)
	a := teams[0].ID

	showcase := createRolePhase(t, d, "showcase", RoleExhibition)
	seeding := createRolePhase(t, d, "seeding", RoleSeeding)
	createPlacements(t, d, showcase.ID, a, MatchStateComplete, 1, 2, 3)
	createPlacements(t, d, seeding.ID, a, MatchStateScheduled, 1, 2, 3)

	// Driver #2 deactivated before the event, effective from index 0,
	// with the rotation starting on #3.
	live := []modules.Driver{rosterOf(3, nil)[0], rosterOf(3, nil)[2]}
	withDriverRoster(t, stubRoster{
		rosters: map[uint][]modules.Driver{a: live},
		anchors: map[uint][]modules.RotationAnchor{a: {{FromIndex: 0, Start: 1, Drivers: live}}},
	})
	ctx := context.Background()

	for _, c := range []struct {
		phase GamePhase
		want  []int
	}{
		{showcase, []int{1, 3, 1}},
		{seeding, []int{3, 1, 3}},
	} {
		asg := m.driverAssignerFor(ctx, c.phase)
		if asg == nil {
			t.Fatalf("%s: expected an assigner", c.phase.Name)
		}
		for k, want := range c.want {
			if got := asg.driver(a, k); got == nil || got.Number != want {
				t.Errorf("%s match %d driver = %+v, want #%d", c.phase.Name, k+1, got, want)
			}
		}
	}
}

// TestDriverOffsetsFollowSequence verifies the offsets follow the
// advancement dependency order rather than phase ID: a phase that
// selects from a higher-ID phase plays after it.
func TestDriverOffsetsFollowSequence(t *testing.T) {
	m, d := newTestModule(t)
	teams := seedTeams(t, d, 1)
	a := teams[0].ID

	finals := createRolePhase(t, d, "finals", RoleFinal)
	seeding := createRolePhase(t, d, "seeding", RoleSeeding)
	if err := d.Create(&GamePhaseAdvancementFilter{GamePhaseID: finals.ID, Filter: "Roster", SelectFrom: seeding.ID}).Error; err != nil {
		t.Fatalf("create filter: %v", err)
	}
	createPlacements(t, d, seeding.ID, a, MatchStateComplete, 1, 2)
	createPlacements(t, d, finals.ID, a, MatchStateScheduled, 1)

	got, err := m.driverOffsets(context.Background(), finals)
	if err != nil {
		t.Fatalf("driverOffsets(finals): %v", err)
	}
	if got[a] != 2 {
		t.Errorf("finals offset = %d, want 2 from the seeding phase it follows", got[a])
	}
	got, err = m.driverOffsets(context.Background(), seeding)
	if err != nil {
		t.Fatalf("driverOffsets(seeding): %v", err)
	}
	if got[a] != 0 {
		t.Errorf("seeding offset = %d, want 0: the finals come after it", got[a])
	}
}

// TestDriverAssignerDegrades verifies drivers never break a schedule:
// no provider, an empty roster set, or a failing provider all yield no
// assigner.
func TestDriverAssignerDegrades(t *testing.T) {
	m, d := newTestModule(t)
	phase := createRolePhase(t, d, "seeding", RoleSeeding)
	ctx := context.Background()

	withDriverRoster(t, nil)
	if m.driverAssignerFor(ctx, phase) != nil {
		t.Error("no provider must yield no assigner")
	}
	withDriverRoster(t, stubRoster{})
	if m.driverAssignerFor(ctx, phase) != nil {
		t.Error("no rosters must yield no assigner")
	}
	withDriverRoster(t, stubRoster{err: fmt.Errorf("boom")})
	if m.driverAssignerFor(ctx, phase) != nil {
		t.Error("a failing provider must yield no assigner")
	}
}

// TestTeamSchedulesDrivers verifies the team sheets carry the Driver
// column and roster line when rosters exist, and render unchanged
// without them.
func TestTeamSchedulesDrivers(t *testing.T) {
	m, phase, teams := teamScheduleFixture(t, false, MatchStateScheduled)
	target := fmt.Sprintf("/ui/mod/game/schedule/phases/%d/teams", phase.ID)

	withDriverRoster(t, nil)
	_, body, _ := routerReq(t, m, nil, http.MethodGet, target, "")
	assertNotContains(t, body, "schedule-team-driver", "Roster:", ">Driver<")

	// Team 2 plays matches 1 and 2: driver #1 (unnamed) then #2 (Alex).
	withDriverRoster(t, stubRoster{rosters: map[uint][]modules.Driver{
		teams[1].ID: rosterOf(2, map[int]string{2: "Alex"}),
	}})
	code, body, _ := routerReq(t, m, nil, http.MethodGet, target, "")
	if code != http.StatusOK {
		t.Fatalf("team schedules = %d, want 200: %s", code, body)
	}
	segs := blockSegments(t, body)
	if len(segs) != 4 {
		t.Fatalf("%d blocks, want 3", len(segs)-1)
	}
	assertContains(t, body, `<th class="schedule-team-meta">Driver</th>`)
	assertContains(t, segs[2],
		"Roster: 2 drivers &middot; starts with #1 this phase",
		`<td class="schedule-team-meta schedule-team-driver">#1</td>`,
		`<td class="schedule-team-meta schedule-team-driver">#2 Alex</td>`,
	)
	// A team without a roster keeps the column, with a dash.
	assertContains(t, segs[1], `<td class="schedule-team-meta schedule-team-driver">&mdash;</td>`)
	assertNotContains(t, segs[1], "Roster:")
}

// TestQueuePlateDrivers verifies the queue plate names the driver up
// for each queued team, counting the team's earlier matches in the
// phase.
func TestQueuePlateDrivers(t *testing.T) {
	m, d, phase := queueFixture(t)
	ctx := context.Background()

	queued, err := gorm.G[MatchPlacement](d.DB).
		Where("phase_id = ? AND match = ?", phase.ID, 6).
		Order("field_id, position_id").
		Find(ctx)
	if err != nil || len(queued) < 2 {
		t.Fatalf("load queued placements: %v (%d)", err, len(queued))
	}
	first, second := queued[0].TeamID, queued[1].TeamID

	// The first team already played match 1 of this phase, so match 6
	// is its second turn: driver #2 of 3.  The second team's first
	// turn is #1, named.
	createPlatePlacement(t, d, phase.ID, queued[0].FieldID, first, 0, 1, FieldPosition{ID: queued[0].PositionID}, MatchStateComplete)
	withDriverRoster(t, stubRoster{rosters: map[uint][]modules.Driver{
		first:  rosterOf(3, nil),
		second: rosterOf(2, map[int]string{1: "Sam"}),
	}})

	code, body, _ := routerReq(t, m, nil, http.MethodGet, "/ui/mod/game/plates/queue/1/data", "")
	if code != http.StatusOK {
		t.Fatalf("queue plate data = %d, want 200: %s", code, body)
	}
	var data queuePlateData
	if err := json.Unmarshal([]byte(body), &data); err != nil {
		t.Fatalf("decode queue plate data: %v", err)
	}
	drivers := map[int]*queuePlateDriverData{}
	for _, f := range data.Fields {
		for _, s := range f.Segments {
			if s.Team != nil {
				drivers[s.Team.Number] = s.Team.Driver
			}
		}
	}
	numberOf := func(id uint) int {
		tm, err := gorm.G[MatchPlacement](d.DB).Preload("Team", nil).Where("team_id = ?", id).First(ctx)
		if err != nil {
			t.Fatalf("load team: %v", err)
		}
		return tm.Team.Number
	}
	if got := drivers[numberOf(first)]; got == nil || got.Number != 2 || got.Name != "Driver #2" {
		t.Errorf("first team driver = %+v, want #2 Driver #2", got)
	}
	if got := drivers[numberOf(second)]; got == nil || got.Number != 1 || got.Name != "Sam" {
		t.Errorf("second team driver = %+v, want #1 Sam", got)
	}
	if strings.Count(body, `"driver"`) != 2 {
		t.Errorf("only teams with rosters carry a driver: %s", body)
	}

	_, page, _ := routerReq(t, m, nil, http.MethodGet, "/ui/mod/game/plates/queue/1", "")
	assertContains(t, page, `<div class="queue-team-driver">Driver #2</div>`, `<div class="queue-team-driver">Sam</div>`)
}

// TestTeamRotationSlots verifies the rotation numbering: phases in
// sequence order without Exhibition or the candidate phase, matches in
// order, Started for anything past Queued, and "now" on the first match
// not yet started.
func TestTeamRotationSlots(t *testing.T) {
	m, d := newTestModule(t)
	teams := seedTeams(t, d, 1)
	a := teams[0].ID

	practice := createRolePhase(t, d, "practice", RoleExhibition)
	seeding := createRolePhase(t, d, "seeding", RoleSeeding)
	createPlacements(t, d, practice.ID, a, MatchStateComplete, 1)
	createPlacements(t, d, CandidatePhase, a, MatchStateScheduled, 1)
	createPlacements(t, d, seeding.ID, a, MatchStateComplete, 3)
	createPlacements(t, d, seeding.ID, a, MatchStateScorable, 5)
	createPlacements(t, d, seeding.ID, a, MatchStateQueued, 8)
	createPlacements(t, d, seeding.ID, a, MatchStateScheduled, 9)

	slots, err := m.TeamRotationSlots(context.Background(), a)
	if err != nil {
		t.Fatalf("TeamRotationSlots: %v", err)
	}
	var got []string
	for _, s := range slots {
		got = append(got, fmt.Sprintf("%d:%s%d:%v", s.Index, s.PhaseName, s.Match, s.Started))
	}
	want := "0:seeding3:true 1:seeding5:true 2:seeding8:false 3:seeding9:false"
	if strings.Join(got, " ") != want {
		t.Errorf("slots = %v, want %s", got, want)
	}
	if now := RotationNow(slots); now != 2 {
		t.Errorf("RotationNow = %d, want 2 (the queued match)", now)
	}
	if now := RotationNow(slots[:2]); now != 2 {
		t.Errorf("RotationNow with everything started = %d, want 2 (just past the end)", now)
	}
}

// TestDriverAssignerAnchors verifies the printouts follow the rotation
// anchors: the sheets name the driver of each epoch.
func TestDriverAssignerAnchors(t *testing.T) {
	m, phase, teams := teamScheduleFixture(t, false, MatchStateScheduled)
	// Team 2 plays matches 1 and 2 (rotation indexes 0 and 1).  Its
	// first match was driven from a three-driver roster; from index 1
	// a two-driver roster takes over, starting on its second driver.
	withDriverRoster(t, stubRoster{
		rosters: map[uint][]modules.Driver{teams[1].ID: rosterOf(2, map[int]string{2: "Cy"})},
		anchors: map[uint][]modules.RotationAnchor{teams[1].ID: {
			{FromIndex: 0, Start: 2, Drivers: rosterOf(3, nil)},
			{FromIndex: 1, Start: 1, Drivers: rosterOf(2, nil)},
		}},
	})
	_, body, _ := routerReq(t, m, nil, http.MethodGet, fmt.Sprintf("/ui/mod/game/schedule/phases/%d/teams", phase.ID), "")
	segs := blockSegments(t, body)
	assertContains(t, segs[2],
		`<td class="schedule-team-meta schedule-team-driver">#3</td>`,
		`<td class="schedule-team-meta schedule-team-driver">#2 Cy</td>`,
	)
}
