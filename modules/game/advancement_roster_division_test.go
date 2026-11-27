package game

import (
	"context"
	"testing"

	"github.com/gizmo-platform/gameday/modules/team"
)

// divisionTeams builds a two-division field: Alpha with three teams
// and Beta with two.
func divisionTeams(t *testing.T, m *Module) ([]team.Team, []team.Team, []team.Team) {
	t.Helper()

	region := ensureDivisionRegion(t, m.db)
	alpha := seedDivisionTeams(t, m.db, region, 950, "Alpha", 3)
	beta := seedDivisionTeams(t, m.db, region, 960, "Beta", 2)
	all := append(append([]team.Team{}, alpha...), beta...)
	return alpha, beta, all
}

// TestRunAdvancementFiltersWhenSeesDivisionRoster verifies that a
// filter's When expression sees only the division's roster on a
// division pass: len(Roster) answers for the division being scheduled,
// so a filter that requires four teams runs nowhere on a 3-and-2
// division field even though the whole field has five, while a filter
// sized to the division runs on exactly that division.
func TestRunAdvancementFiltersWhenSeesDivisionRoster(t *testing.T) {
	m, _ := newTestModule(t)
	ctx := context.Background()
	alpha, _, all := divisionTeams(t, m)

	mkPhase := func(when string) GamePhase {
		return GamePhase{
			Name:          "showcase",
			ScheduleType:  "RandomSeeding",
			DivisionAware: true,
			AdvancementFilters: []GamePhaseAdvancementFilter{{
				Filter:     "Roster",
				Mode:       GamePhaseAdvancementFilterModeInclude,
				SelectFrom: 0,
				When:       when,
			}},
		}
	}

	cases := []struct {
		name     string
		when     string
		division string
		want     int
	}{
		{"division below threshold", "len(Roster) >= 4", "Alpha", 0},
		{"other division below threshold", "len(Roster) >= 4", "Beta", 0},
		{"whole field above threshold", "len(Roster) >= 4", "", len(all)},
		{"division-sized filter runs", "len(Roster) == 3", "Alpha", len(alpha)},
		{"division-sized filter skips other", "len(Roster) == 3", "Beta", 0},
	}
	for _, tc := range cases {
		advancing, _, err := m.runAdvancementFilters(ctx, mkPhase(tc.when), []GamePhase{}, map[uint]bool{}, tc.division, all)
		if err != nil {
			t.Fatalf("%s: runAdvancementFilters: %v", tc.name, err)
		}
		if len(advancing) != tc.want {
			t.Errorf("%s: advancing %d teams, want %d", tc.name, len(advancing), tc.want)
		}
	}
}

// TestWhenSuppressedDivisionRoster verifies that a phase Suppress
// expression sees the division's roster on a division pass and the
// whole field's roster on a whole-field pass.
func TestWhenSuppressedDivisionRoster(t *testing.T) {
	m, d := newTestModule(t)
	ctx := context.Background()
	_, _, all := divisionTeams(t, m)

	phase := createPhase(t, d, GamePhase{
		Name:           "showcase",
		ScheduleType:   "RandomSeeding",
		ScoreSummation: "Total",
		DivisionAware:  true,
		Suppress:       "len(Roster) < 4",
	})

	cases := []struct {
		division string
		want     bool
	}{
		{"Alpha", true},
		{"Beta", true},
		{"", false},
	}
	for _, tc := range cases {
		suppressed, err := m.whenSuppressed(ctx, phase, []GamePhase{}, map[uint]bool{}, all, tc.division)
		if err != nil {
			t.Fatalf("division %q: whenSuppressed: %v", tc.division, err)
		}
		if suppressed != tc.want {
			t.Errorf("division %q: suppressed = %v, want %v", tc.division, suppressed, tc.want)
		}
	}
}

// TestFilterContextDivisionRosterScoping verifies that both Roster and
// Remaining (and therefore Pool()) are scoped to the division on a
// division pass, so len(Roster) in a SliceExpr evaluated against the
// filter context answers for the division being scheduled.
func TestFilterContextDivisionRosterScoping(t *testing.T) {
	m, _ := newTestModule(t)
	_, _, all := divisionTeams(t, m)

	sctx := filterContext(all, nil, nil, "Alpha")
	if len(sctx.Roster) != 3 || len(sctx.Remaining) != 3 {
		t.Errorf("division pass: Roster %d / Remaining %d, want 3 / 3", len(sctx.Roster), len(sctx.Remaining))
	}
	if len(sctx.Pool()) != 3 {
		t.Errorf("division pass: Pool() = %d, want 3", len(sctx.Pool()))
	}

	sctx = filterContext(all, nil, nil, "")
	if len(sctx.Roster) != 5 || len(sctx.Remaining) != 5 {
		t.Errorf("whole-field pass: Roster %d / Remaining %d, want 5 / 5", len(sctx.Roster), len(sctx.Remaining))
	}

	blocked := map[uint]struct{}{all[0].ID: {}}
	sctx = filterContext(all, nil, blocked, "Alpha")
	if len(sctx.Roster) != 3 {
		t.Errorf("division pass with blocklist: Roster = %d, want 3 (blocklist prunes Remaining, not Roster)", len(sctx.Roster))
	}
	if len(sctx.Remaining) != 2 {
		t.Errorf("division pass with blocklist: Remaining = %d, want 2", len(sctx.Remaining))
	}
}

// TestRunAdvancementFiltersSliceExprSeesDivisionRoster verifies the
// production case end to end: a ScoreboardRanking SliceExpr of the
// form len(Roster) > 32 ? 14 : 7 decides with the division's team
// count on a division pass, matching the division-pruned scoreboard
// the same pass slices.
func TestRunAdvancementFiltersSliceExprSeesDivisionRoster(t *testing.T) {
	m, d := newTestModule(t)
	ctx := context.Background()
	alpha, _, all := divisionTeams(t, m)

	src := GamePhase{Name: "seeding", ScoreSummation: "AverageWithMulligan", ScheduleType: "RandomSeeding"}
	if err := d.Create(&src).Error; err != nil {
		t.Fatalf("create source phase: %v", err)
	}
	for i, tr := range all {
		ms := MatchScore{Score: (len(all) - i) * 10, GamePhaseID: src.ID, TeamID: tr.ID}
		if err := d.Create(&ms).Error; err != nil {
			t.Fatalf("create match score: %v", err)
		}
	}

	phase := GamePhase{Name: "semis", ScoreSummation: "Total", ScheduleType: "OneShot", DivisionAware: true}
	if err := d.Create(&phase).Error; err != nil {
		t.Fatalf("create phase: %v", err)
	}
	filt := GamePhaseAdvancementFilter{
		GamePhaseID: phase.ID,
		Filter:      "ScoreboardRanking",
		Rule:        "Top",
		Mode:        GamePhaseAdvancementFilterModeInclude,
		SelectFrom:  src.ID,
		SliceExpr:   "len(Roster) <= 3 ? 1 : 3",
	}
	if err := d.Create(&filt).Error; err != nil {
		t.Fatalf("create filter: %v", err)
	}
	phase.AdvancementFilters = []GamePhaseAdvancementFilter{filt}

	advancing, _, err := m.runAdvancementFilters(ctx, phase, []GamePhase{}, map[uint]bool{}, "Alpha", all)
	if err != nil {
		t.Fatalf("division pass: runAdvancementFilters: %v", err)
	}
	if len(advancing) != 1 {
		t.Errorf("division pass: advancing %d teams, want 1 (SliceExpr sized by division roster)", len(advancing))
	}
	for id := range advancing {
		if id != alpha[0].ID {
			t.Errorf("division pass: team %d advanced from outside the division scoreboard", id)
		}
	}

	advancing, _, err = m.runAdvancementFilters(ctx, phase, []GamePhase{}, map[uint]bool{}, "", all)
	if err != nil {
		t.Fatalf("whole-field pass: runAdvancementFilters: %v", err)
	}
	if len(advancing) != 3 {
		t.Errorf("whole-field pass: advancing %d teams, want 3 (SliceExpr sized by whole-field roster)", len(advancing))
	}
}
