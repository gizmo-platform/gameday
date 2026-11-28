package game

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"gorm.io/gorm"
)

// Division-aware suppression is measured once per division.  A phase
// whose condition holds for only some divisions still has a round to
// schedule for the rest, and treating one small division's verdict as
// the field's used to hide the phase's Generate control entirely, which
// is the wedge these tests pin closed.

// TestPhaseSuppressionPartialDivisionsStaySchedulable verifies that a
// division aware phase suppressed for the small divisions is still
// schedulable while an unsuppressed division remains, and that the
// operator-facing note names only the suppressed divisions.
func TestPhaseSuppressionPartialDivisionsStaySchedulable(t *testing.T) {
	m, d := newTestModule(t)
	ctx := context.Background()
	_, _, all := divisionTeams(t, m)

	phase := createPhase(t, d, GamePhase{
		Name:           "wildcard",
		ScheduleType:   "OneShot",
		ScoreSummation: "Total",
		DivisionAware:  true,
		Suppress:       "len(Roster) < 3",
		SuppressMsg:    "Fewer than 3 teams: no wildcard round",
	})

	phases, complete := loadGateState(t, m, ctx)
	sup, err := m.phaseSuppression(ctx, phase, phases, complete, all)
	if err != nil {
		t.Fatalf("phaseSuppression: %v", err)
	}
	if sup.fully {
		t.Errorf("fully suppressed = true, want false (Alpha has enough teams): %v", sup.names())
	}
	if !sup.suppressed("Beta") {
		t.Error("Beta (2 teams) is not suppressed, want suppressed")
	}
	if sup.suppressed("Alpha") {
		t.Error("Alpha (3 teams) is suppressed, want unsuppressed")
	}
	note := sup.note()
	if !strings.Contains(note, "Beta") || strings.Contains(note, "Alpha") {
		t.Errorf("note = %q, want it to name Beta and not Alpha", note)
	}
	if !strings.Contains(note, "Fewer than 3 teams: no wildcard round") {
		t.Errorf("note = %q, want it to carry the configured message", note)
	}
}

// TestPhaseSuppressionAllDivisionsBlocks pins the other side: once every
// division is suppressed the phase really is unschedulable, and the
// message is the plain configured one, since naming every division adds
// nothing an operator can act on.
func TestPhaseSuppressionAllDivisionsBlocks(t *testing.T) {
	m, d := newTestModule(t)
	ctx := context.Background()
	_, _, all := divisionTeams(t, m)

	phase := createPhase(t, d, GamePhase{
		Name:           "wildcard",
		ScheduleType:   "OneShot",
		ScoreSummation: "Total",
		DivisionAware:  true,
		Suppress:       "len(Roster) < 100",
		SuppressMsg:    "Fewer than 100 teams: no wildcard round",
	})

	phases, complete := loadGateState(t, m, ctx)
	sup, err := m.phaseSuppression(ctx, phase, phases, complete, all)
	if err != nil {
		t.Fatalf("phaseSuppression: %v", err)
	}
	if !sup.fully {
		t.Errorf("fully suppressed = false, want true (no division reaches 100 teams)")
	}
	if got := sup.note(); got != "Fewer than 100 teams: no wildcard round" {
		t.Errorf("note = %q, want the configured message alone", got)
	}
}

// TestPhaseSuppressionWholeField verifies that a phase which is not
// division aware keeps its single whole-field verdict: it is either
// suppressed or it is not, with no division to split the difference.
func TestPhaseSuppressionWholeField(t *testing.T) {
	m, d := newTestModule(t)
	ctx := context.Background()

	phase := createPhase(t, d, GamePhase{
		Name:           "finals",
		ScheduleType:   "OneShot",
		ScoreSummation: "Total",
		Suppress:       "len(Roster) < 100",
		SuppressMsg:    "field too small",
	})
	teams := seedTeams(t, d, 6)

	phases, complete := loadGateState(t, m, ctx)
	sup, err := m.phaseSuppression(ctx, phase, phases, complete, teams)
	if err != nil {
		t.Fatalf("phaseSuppression: %v", err)
	}
	if !sup.fully || !sup.suppressed("") {
		t.Errorf("fully = %v, suppressed(\"\") = %v, want both true", sup.fully, sup.suppressed(""))
	}
	if got := sup.note(); got != "field too small" {
		t.Errorf("note = %q, want the configured message", got)
	}
}

// TestTeamsExcludingSuppressedDivisions verifies the filter that keeps a
// suppressed division's teams out of the generator, and that a verdict
// with nothing suppressed leaves the roster untouched.
func TestTeamsExcludingSuppressedDivisions(t *testing.T) {
	m, _ := newTestModule(t)
	ctx := context.Background()
	alpha, beta, all := divisionTeams(t, m)

	phase := createPhase(t, m.db, GamePhase{
		Name:          "wildcard",
		DivisionAware: true,
		Suppress:      "len(Roster) < 3",
		SuppressMsg:   "too few teams",
	})
	phases, complete := loadGateState(t, m, ctx)
	sup, err := m.phaseSuppression(ctx, phase, phases, complete, all)
	if err != nil {
		t.Fatalf("phaseSuppression: %v", err)
	}

	got := teamsExcludingSuppressedDivisions(all, sup)
	if len(got) != len(alpha) {
		t.Errorf("kept %d teams, want Alpha's %d", len(got), len(alpha))
	}
	for _, tr := range got {
		if tr.Division.Name != "Alpha" {
			t.Errorf("team %d (%s) survived from division %s", tr.ID, tr.Name, tr.Division.Name)
		}
	}
	for _, tr := range beta {
		for _, kept := range got {
			if kept.ID == tr.ID {
				t.Errorf("Beta team %d survived, want it dropped", tr.ID)
			}
		}
	}

	unsuppressed := phaseSuppression{suppressedDivisions: map[string]bool{}}
	if all := teamsExcludingSuppressedDivisions(all, unsuppressed); len(all) != len(alpha)+len(beta) {
		t.Errorf("nothing-suppressed verdict kept %d teams, want all %d", len(all), len(alpha)+len(beta))
	}
}

// TestPreviewSkipsSuppressedDivisionTeams drives the real preview
// handler on a division aware phase suppressed for one division and
// verifies the candidates cover only the division that plays the round.
func TestPreviewSkipsSuppressedDivisionTeams(t *testing.T) {
	m, d := newTestModule(t)
	ctx := context.Background()
	alpha, _, all := divisionTeams(t, m)
	seedFieldPosition(t, d, "Test")

	phase := createPhase(t, d, GamePhase{
		Name:           "wildcard",
		ScheduleType:   "OneShot",
		ScoreSummation: "Total",
		DivisionAware:  true,
		Suppress:       "len(Roster) < 3",
		SuppressMsg:    "Fewer than 3 teams: no wildcard round",
	})

	field, err := gorm.G[Field](d.DB).Where(&Field{Name: "Field 1"}).First(ctx)
	if err != nil {
		t.Fatalf("find Field 1: %v", err)
	}
	teamIDs := make([]string, 0, len(all))
	for _, tr := range all {
		teamIDs = append(teamIDs, fmt.Sprintf("%d", tr.ID))
	}

	w := postSchedulePreview(t, m, phase.ID, []string{fmt.Sprintf("%d", field.ID)}, teamIDs)
	if w.Code != 200 {
		t.Fatalf("preview status = %d, want 200 (the round still runs for Alpha)", w.Code)
	}

	placements, err := gorm.G[MatchPlacement](d.DB).Where(&MatchPlacement{PhaseID: CandidatePhase}).Find(ctx)
	if err != nil {
		t.Fatalf("find candidate placements: %v", err)
	}
	if len(placements) == 0 {
		t.Fatal("no candidate placements created for the division that plays the round")
	}
	alphaIDs := make(map[uint]bool, len(alpha))
	for _, tr := range alpha {
		alphaIDs[tr.ID] = true
	}
	for _, p := range placements {
		if !alphaIDs[p.TeamID] {
			t.Errorf("candidate placement for team %d is outside Alpha: the suppressed division was scheduled", p.TeamID)
		}
	}
}

// TestPreviewRefusesFullySuppressedPhase pins that the gate still blocks
// a phase with no playable division: the operator gets the error page and
// nothing is written.
func TestPreviewRefusesFullySuppressedPhase(t *testing.T) {
	m, d := newTestModule(t)
	ctx := context.Background()
	_, _, all := divisionTeams(t, m)
	seedFieldPosition(t, d, "Test")

	phase := createPhase(t, d, GamePhase{
		Name:           "wildcard",
		ScheduleType:   "OneShot",
		ScoreSummation: "Total",
		DivisionAware:  true,
		Suppress:       "len(Roster) < 100",
		SuppressMsg:    "Fewer than 100 teams: no wildcard round",
	})

	field, err := gorm.G[Field](d.DB).Where(&Field{Name: "Field 1"}).First(ctx)
	if err != nil {
		t.Fatalf("find Field 1: %v", err)
	}
	teamIDs := make([]string, 0, len(all))
	for _, tr := range all {
		teamIDs = append(teamIDs, fmt.Sprintf("%d", tr.ID))
	}

	w := postSchedulePreview(t, m, phase.ID, []string{fmt.Sprintf("%d", field.ID)}, teamIDs)
	if !strings.Contains(w.Body.String(), "currently suppressed") {
		t.Errorf("body does not report the suppression: %s", w.Body.String())
	}
	count, err := gorm.G[MatchPlacement](d.DB).Where(&MatchPlacement{PhaseID: CandidatePhase}).Count(ctx, "*")
	if err != nil {
		t.Fatalf("count candidate placements: %v", err)
	}
	if count != 0 {
		t.Errorf("candidate placements created = %d, want 0 for a fully suppressed phase", count)
	}
}

// TestSelectTeamsSkipsSuppressedDivision covers the team picker: a
// division the round does not run for contributes no advancing teams and
// the page says why, so the operator is not silently offered fewer
// teams than the field has.
func TestSelectTeamsSkipsSuppressedDivision(t *testing.T) {
	m, d := newTestModule(t)
	divisionTeams(t, m)

	phase := createPhase(t, d, GamePhase{
		Name:           "wildcard",
		ScheduleType:   "OneShot",
		ScoreSummation: "Total",
		DivisionAware:  true,
		Suppress:       "len(Roster) < 3",
		SuppressMsg:    "Fewer than 3 teams: no wildcard round",
	})
	createGateFilter(t, d, GamePhaseAdvancementFilter{
		GamePhaseID: phase.ID,
		Filter:      "Roster",
		Rule:        "PickAll",
		Mode:        GamePhaseAdvancementFilterModeInclude,
		SelectFrom:  0,
	})

	code, body, _ := routerReq(t, m, adminContext(), "GET",
		"/ui/mod/game/schedule/phases/"+fmt.Sprint(phase.ID)+"/select-teams?st=OneShot", "")
	if code != 200 {
		t.Fatalf("status = %d, want 200: %s", code, body)
	}
	if !strings.Contains(body, "Beta: Fewer than 3 teams: no wildcard round") {
		t.Errorf("page is missing the suppressed-division note: %s", body)
	}

	// The picker offers exactly the teams of the divisions that play
	// the round: Alpha's three, and none of the field's other two.
	// Only the picker labels options with their division, so counting
	// those labels counts picker entries.
	if got := strings.Count(body, "(Alpha / Test)"); got != 3 {
		t.Errorf("picker offers %d Alpha teams, want 3", got)
	}
	if got := strings.Count(body, "(Beta / Test)"); got != 0 {
		t.Errorf("picker offers %d Beta teams, want 0 (the division does not play this round)", got)
	}
}

// TestPhaseSchedulableIgnoresSuppressedDivisions verifies that a filter
// which would only be needed in a suppressed division cannot block the
// phase: the division runs no filters at all, so there is nothing for it
// to demand.
func TestPhaseSchedulableIgnoresSuppressedDivisions(t *testing.T) {
	ctx := context.Background()

	cases := []struct {
		name        string
		suppress    string
		wantCanRun  bool
		wantCalling bool
	}{
		{
			// Alpha (3 teams) is suppressed; the filter's When
			// holds only there, so nothing requires it.
			name:       "filter needed only in a suppressed division",
			suppress:   "len(Roster) > 2",
			wantCanRun: true,
		},
		{
			// The same setup with no suppression: Alpha needs
			// the filter, and its unfinished source blocks.
			name:       "same filter with no suppression blocks",
			suppress:   "",
			wantCanRun: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m, d := newTestModule(t)
			stub := &readinessStub{name: "GateStub", ok: true}
			withFilter(t, stub.name, stub)
			_, _, all := divisionTeams(t, m)

			seeding := createPhase(t, d, GamePhase{Name: "Seeding"})
			phase := createPhase(t, d, GamePhase{
				Name:          "wildcard",
				DivisionAware: true,
				Suppress:      tc.suppress,
				SuppressMsg:   "round skipped",
			})
			createGateFilter(t, d, GamePhaseAdvancementFilter{
				GamePhaseID: phase.ID,
				Filter:      stub.name,
				Rule:        "TopWildcard",
				Mode:        GamePhaseAdvancementFilterModeInclude,
				SelectFrom:  seeding.ID,
				SliceExpr:   "4",
				When:        "len(Roster) > 2",
			})

			phases, complete := loadGateState(t, m, ctx)

			verdict, err := m.phaseSchedulable(ctx, phase, phases, complete, all)
			if err != nil {
				t.Fatalf("phaseSchedulable: %v", err)
			}
			if verdict.CanRun != tc.wantCanRun {
				t.Errorf("CanRun = %v, want %v (reasons %v)", verdict.CanRun, tc.wantCanRun, verdict.Reasons)
			}
			if tc.wantCanRun && stub.calls != 0 {
				t.Errorf("readiness asked %d times, want 0 for a filter nothing requires", stub.calls)
			}
		})
	}
}
