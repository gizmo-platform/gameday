package game

import (
	"context"
	"strings"
	"testing"

	"github.com/gizmo-platform/gameday/modules/team"
)

func TestParseParticipationRoleRule(t *testing.T) {
	cases := []struct {
		rule     string
		wantErr  string
		wantRole []team.ParticipationRole
	}{
		{rule: "Exhibition", wantRole: []team.ParticipationRole{team.RoleExhibition}},
		{rule: "Exhibition,NonAdvancing", wantRole: []team.ParticipationRole{team.RoleExhibition, team.RoleNonAdvancing}},
		{rule: " Exhibition , NonAdvancing ", wantRole: []team.ParticipationRole{team.RoleExhibition, team.RoleNonAdvancing}},
		{rule: "Standard", wantRole: []team.ParticipationRole{""}},
		// A trailing comma is not an authoring error.
		{rule: "Exhibition,", wantRole: []team.ParticipationRole{team.RoleExhibition}},
		{rule: "", wantErr: "must name at least one role"},
		{rule: "  ,  ", wantErr: "must name at least one role"},
		{rule: "Bogus", wantErr: `unknown role "Bogus"`},
		{rule: "Exhibition,Bogus", wantErr: `unknown role "Bogus"`},
	}
	for _, tc := range cases {
		roles, err := parseParticipationRoleRule(tc.rule)
		if tc.wantErr != "" {
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("parseParticipationRoleRule(%q) err = %v, want containing %q", tc.rule, err, tc.wantErr)
			}
			continue
		}
		if err != nil {
			t.Errorf("parseParticipationRoleRule(%q) = error %v, want ok", tc.rule, err)
			continue
		}
		if len(roles) != len(tc.wantRole) {
			t.Errorf("parseParticipationRoleRule(%q) = %v, want %v", tc.rule, roles, tc.wantRole)
			continue
		}
		for _, role := range tc.wantRole {
			if !roles[role] {
				t.Errorf("parseParticipationRoleRule(%q) missing role %q", tc.rule, role)
			}
		}
	}
}

func TestParticipationRoleAdvancementInclude(t *testing.T) {
	sctx := AdvancementFilterContext{
		Roster: map[uint]team.Team{
			1: {ID: 1, Role: team.RoleExhibition},
			2: {ID: 2},
			3: {ID: 3, Role: team.RoleNonAdvancing},
		},
		Candidates: map[uint]team.Team{},
	}
	f := new(ParticipationRoleAdvancement)
	if err := f.Apply(&sctx, "Exhibition,NonAdvancing", GamePhaseAdvancementFilterModeInclude, ""); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if len(sctx.Candidates) != 2 {
		t.Errorf("candidates = %v, want teams 1 and 3", sctx.Candidates)
	}
	if _, ok := sctx.Candidates[2]; ok {
		t.Error("standard team was included by a role rule")
	}
	if len(sctx.Determinations) != 2 {
		t.Fatalf("determinations = %d, want 2", len(sctx.Determinations))
	}
	for _, det := range sctx.Determinations {
		if det.Result != AdvancementDeterminationAccept {
			t.Errorf("determination for team %d = %v, want accept", det.Team.ID, det.Result)
		}
		if !strings.Contains(det.Reason, "participation role") {
			t.Errorf("determination reason missing role explanation: %q", det.Reason)
		}
	}
}

func TestParticipationRoleAdvancementExclude(t *testing.T) {
	sctx := AdvancementFilterContext{
		Roster: map[uint]team.Team{
			1: {ID: 1, Role: team.RoleExhibition},
			2: {ID: 2},
			3: {ID: 3, Role: team.RoleNonAdvancing},
		},
		Candidates: map[uint]team.Team{1: {ID: 1}, 2: {ID: 2}, 3: {ID: 3}},
	}
	f := new(ParticipationRoleAdvancement)
	if err := f.Apply(&sctx, "Exhibition,NonAdvancing", GamePhaseAdvancementFilterModeExclude, ""); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if len(sctx.Candidates) != 1 {
		t.Errorf("candidates = %v, want only team 2", sctx.Candidates)
	}
	if _, ok := sctx.Candidates[2]; !ok {
		t.Error("standard team was excluded, want it to survive")
	}
	for _, det := range sctx.Determinations {
		if det.Result != AdvancementDeterminationReject {
			t.Errorf("determination for team %d = %v, want reject", det.Team.ID, det.Result)
		}
		if !strings.Contains(det.Reason, "participation role") {
			t.Errorf("determination reason missing role explanation: %q", det.Reason)
		}
	}
}

// TestParticipationRoleAdvancementStandard verifies "Standard" in a
// rule names the empty role, so a filter can select (or drop) the
// default state explicitly.
func TestParticipationRoleAdvancementStandard(t *testing.T) {
	sctx := AdvancementFilterContext{
		Roster: map[uint]team.Team{
			1: {ID: 1, Role: team.RoleExhibition},
			2: {ID: 2},
		},
		Candidates: map[uint]team.Team{},
	}
	f := new(ParticipationRoleAdvancement)
	if err := f.Apply(&sctx, "Standard", GamePhaseAdvancementFilterModeInclude, ""); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if len(sctx.Candidates) != 1 {
		t.Errorf("candidates = %v, want only team 2", sctx.Candidates)
	}
}

// TestParticipationRoleAdvancementBadRule verifies Apply surfaces the
// rule parse error instead of silently selecting nobody.
func TestParticipationRoleAdvancementBadRule(t *testing.T) {
	f := new(ParticipationRoleAdvancement)
	for _, rule := range []string{"", "Bogus"} {
		sctx := AdvancementFilterContext{
			Roster:     map[uint]team.Team{1: {ID: 1}},
			Candidates: map[uint]team.Team{},
		}
		if err := f.Apply(&sctx, rule, GamePhaseAdvancementFilterModeInclude, ""); err == nil {
			t.Errorf("Apply with rule %q = nil error, want refusal", rule)
		}
	}
}

// TestRunAdvancementFiltersParticipationRole runs the full pipeline:
// a Roster include feeds the pool and a ParticipationRole exclude
// drops the exhibition and non-advancing teams, so exactly the
// standard teams advance.
func TestRunAdvancementFiltersParticipationRole(t *testing.T) {
	m, d := newTestModule(t)
	ctx := context.Background()

	teams := seedTeams(t, d, 6)
	teams[0].Role = team.RoleExhibition
	teams[1].Role = team.RoleNonAdvancing

	phase := GamePhase{Name: "semifinal", ScoreSummation: "Total", ScheduleType: "RandomSeeding"}
	if err := d.Create(&phase).Error; err != nil {
		t.Fatalf("create phase: %v", err)
	}
	rosterFilter := GamePhaseAdvancementFilter{
		GamePhaseID: phase.ID,
		Filter:      "Roster",
		Rule:        "PickAll",
		Mode:        GamePhaseAdvancementFilterModeInclude,
		SelectFrom:  0,
	}
	roleFilter := GamePhaseAdvancementFilter{
		GamePhaseID: phase.ID,
		Filter:      "ParticipationRole",
		Rule:        "Exhibition,NonAdvancing",
		Mode:        GamePhaseAdvancementFilterModeExclude,
		SelectFrom:  0,
	}
	for _, filt := range []GamePhaseAdvancementFilter{rosterFilter, roleFilter} {
		if err := d.Create(&filt).Error; err != nil {
			t.Fatalf("create filter: %v", err)
		}
	}
	phase.AdvancementFilters = []GamePhaseAdvancementFilter{rosterFilter, roleFilter}

	advancing, determinations, err := m.runAdvancementFilters(ctx, phase, []GamePhase{}, map[uint]bool{}, "", teams)
	if err != nil {
		t.Fatalf("runAdvancementFilters: %v", err)
	}
	if len(advancing) != 4 {
		t.Errorf("advancing = %d teams, want 4 (role teams blocked)", len(advancing))
	}
	for _, blocked := range teams[:2] {
		if _, ok := advancing[blocked.ID]; ok {
			t.Errorf("team %d with role %q advanced, want blocked", blocked.ID, blocked.Role)
		}
	}

	var rejects int
	for _, det := range determinations {
		if det.Filter != "ParticipationRole" {
			continue
		}
		if det.Result != AdvancementDeterminationReject {
			t.Errorf("ParticipationRole determination for team %d = %v, want reject", det.Team.ID, det.Result)
		}
		if !strings.Contains(det.Reason, "participation role") {
			t.Errorf("determination reason = %q, want role explanation", det.Reason)
		}
		rejects++
	}
	if rejects != 2 {
		t.Errorf("ParticipationRole determinations = %d, want 2", rejects)
	}
}
