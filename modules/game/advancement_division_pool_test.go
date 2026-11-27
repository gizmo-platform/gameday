package game

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/gizmo-platform/gameday/modules/team"
	"github.com/gizmo-platform/gameday/pkg/db"
	"gorm.io/gorm"
)

// ensureDivisionRegion get-or-creates the Test region that team rows
// reference, mirroring seedTeams.
func ensureDivisionRegion(t *testing.T, d *db.DB) team.Region {
	t.Helper()

	region, err := gorm.G[team.Region](d.DB).Where(&team.Region{Name: "Test"}).First(context.Background())
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("find Test region: %v", err)
	}
	if region.ID == 0 {
		region = team.Region{Name: "Test"}
		if err := d.Create(&region).Error; err != nil {
			t.Fatalf("create region: %v", err)
		}
	}
	return region
}

// seedDivisionTeams creates a division with n enabled teams and
// returns them with the Division association populated, the shape
// ListTeams hands the scheduling pages.
func seedDivisionTeams(t *testing.T, d *db.DB, region team.Region, base int, name string, n int) []team.Team {
	t.Helper()

	division := team.Division{Name: name}
	if err := d.Create(&division).Error; err != nil {
		t.Fatalf("create division %s: %v", name, err)
	}
	out := make([]team.Team, 0, n)
	for i := range n {
		tr := team.Team{
			Name:       fmt.Sprintf("%s Team %d", name, i+1),
			Number:     base + i,
			DivisionID: division.ID,
			RegionID:   region.ID,
			Division:   division,
		}
		if err := d.Create(&tr).Error; err != nil {
			t.Fatalf("create team: %v", err)
		}
		out = append(out, tr)
	}
	return out
}

// TestRunAdvancementFiltersDivisionScopesPool verifies that the
// roster-sourced pool handed to filters is scoped to the division
// being scheduled: a division pass selects and records only that
// division's teams, so a division-aware phase's per-division runs
// neither cross-advance other divisions nor repeat every team's
// determination on each pass.
func TestRunAdvancementFiltersDivisionScopesPool(t *testing.T) {
	m, d := newTestModule(t)
	ctx := context.Background()

	region := ensureDivisionRegion(t, d)
	alpha := seedDivisionTeams(t, d, region, 900, "Alpha", 3)
	beta := seedDivisionTeams(t, d, region, 910, "Beta", 2)
	teams := append(append([]team.Team{}, alpha...), beta...)

	phase := GamePhase{Name: "showcase", ScheduleType: "RandomSeeding", DivisionAware: true}
	phase.AdvancementFilters = []GamePhaseAdvancementFilter{{
		Filter:     "Roster",
		Mode:       GamePhaseAdvancementFilterModeInclude,
		SelectFrom: 0,
	}}

	cases := []struct {
		division string
		want     []team.Team
	}{
		{"Alpha", alpha},
		{"Beta", beta},
		{"Ghost", nil},
		{"", teams},
	}
	for _, tc := range cases {
		advancing, determinations, err := m.runAdvancementFilters(ctx, phase, []GamePhase{}, map[uint]bool{}, tc.division, teams)
		if err != nil {
			t.Fatalf("division %q: runAdvancementFilters: %v", tc.division, err)
		}
		if len(advancing) != len(tc.want) {
			t.Errorf("division %q: advancing %d teams, want %d", tc.division, len(advancing), len(tc.want))
		}
		for _, tr := range tc.want {
			if _, ok := advancing[tr.ID]; !ok {
				t.Errorf("division %q: team %d missing from advancing set", tc.division, tr.Number)
			}
		}
		if len(determinations) != len(tc.want) {
			t.Errorf("division %q: %d determinations, want %d (one per team in the division)",
				tc.division, len(determinations), len(tc.want))
		}
	}
}

// TestSelectTeamsPageDivisionsNoDuplicateRows reproduces the duplicate
// determination rows a division-aware phase with a roster-sourced
// filter rendered on the team-selection screen: the table must hold
// one row per team across all division passes, not one row per team
// per division.
func TestSelectTeamsPageDivisionsNoDuplicateRows(t *testing.T) {
	m, d := newTestModule(t)

	region := ensureDivisionRegion(t, d)
	seedDivisionTeams(t, d, region, 920, "Alpha", 3)
	seedDivisionTeams(t, d, region, 930, "Beta", 2)
	seedDivisionTeams(t, d, region, 940, "Gamma", 1)

	phase := createPhase(t, d, GamePhase{
		Name:            "showcase",
		ScheduleType:    "RandomSeeding",
		ScoreSummation:  "Total",
		DivisionAware:   true,
	})
	createGateFilter(t, d, GamePhaseAdvancementFilter{
		GamePhaseID: phase.ID,
		Filter:      "Roster",
		Rule:        "AllTeams",
		Mode:        GamePhaseAdvancementFilterModeInclude,
		SelectFrom:  0,
	})

	_, body, _ := routerReq(t, m, adminContext(), "GET",
		fmt.Sprintf("/ui/mod/game/schedule/phases/%d/select-teams?st=RandomSeeding", phase.ID), "")

	// Six enabled teams across three dynamic divisions plus the seeded
	// Open division: every team's determination must appear exactly
	// once even though the filters run one pass per division.
	const wantRows = 6
	if got := strings.Count(body, "Team is part of the full roster"); got != wantRows {
		t.Errorf("determination rows = %d, want %d (one per team, not one per team per division)", got, wantRows)
	}
}
