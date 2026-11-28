package game

import (
	"context"
	"slices"
	"strings"
	"testing"
)

// lintSimGateConfig is the shape every simulation test shares: phase 1
// ("Seeding") takes the whole roster, and the phases built around it
// read from Seeding's scoreboard.
func lintSimGateConfig(phases ...GamePhase) Config {
	seeding := GamePhase{
		ID:   1,
		Name: "Seeding",
		AdvancementFilters: []GamePhaseAdvancementFilter{{
			Filter: "Roster",
			Rule:   "all teams",
			Mode:   GamePhaseAdvancementFilterModeInclude,
		}},
	}
	return Config{Game: Game{Phases: append([]GamePhase{seeding}, phases...)}}
}

func lintProblemTexts(errs []error) string {
	parts := make([]string, 0, len(errs))
	for _, err := range errs {
		parts = append(parts, err.Error())
	}
	return strings.Join(parts, "\n")
}

func TestLintSweepSizes(t *testing.T) {
	c := Config{Game: Game{Phases: []GamePhase{{
		ID:       1,
		Name:     "P",
		Suppress: "len(Roster) < 8",
		AdvancementFilters: []GamePhaseAdvancementFilter{{
			SliceExpr: "len(Roster) > 32 ? 14 : 7",
			When:      "len(Roster) >= 4",
		}},
	}}}}

	got, capped := lintSweepSizes(c)
	if capped {
		t.Error("did not expect the sweep to hit the ceiling")
	}
	want := []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 13, 14, 15, 31, 32, 33}
	if !slices.Equal(got, want) {
		t.Errorf("sweep sizes = %v, want %v", got, want)
	}
}

func TestLintSweepSizesCeiling(t *testing.T) {
	c := Config{Game: Game{Phases: []GamePhase{{
		ID:       1,
		Name:     "P",
		Suppress: "len(Roster) < 5000",
	}}}}

	got, capped := lintSweepSizes(c)
	if !capped {
		t.Error("expected the ceiling to trip on 5000")
	}
	if !slices.Equal(got, []int{1, 2, 3}) {
		t.Errorf("sweep sizes = %v, want the small defaults only", got)
	}
}

func TestLintTypedExpressionProblems(t *testing.T) {
	cases := []struct {
		name     string
		phase    GamePhase
		contains string
	}{
		{
			name: "suppress typo",
			phase: GamePhase{
				ID:       1,
				Name:     "P",
				Suppress: "len(Rosters) < 8",
			},
			contains: "Suppress: expression does not compile",
		},
		{
			name: "when unknown identifier",
			phase: GamePhase{
				ID: 1, Name: "P",
				AdvancementFilters: []GamePhaseAdvancementFilter{{
					Filter: "Roster",
					When:   "Foo",
				}},
			},
			contains: "When: expression does not compile",
		},
		{
			name: "when yields non-bool",
			phase: GamePhase{
				ID: 1, Name: "P",
				AdvancementFilters: []GamePhaseAdvancementFilter{{
					Filter: "Roster",
					When:   "len(Roster)",
				}},
			},
			contains: "When: expression does not compile",
		},
		{
			name: "slice yields non-int",
			phase: GamePhase{
				ID: 1, Name: "P",
				AdvancementFilters: []GamePhaseAdvancementFilter{{
					Filter:    "ScoreboardRanking",
					SliceExpr: `"four"`,
				}},
			},
			contains: "SliceExpr: expression does not compile",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			problems := LintConfig(Config{Game: Game{Phases: []GamePhase{tc.phase}}})
			if len(problems) != 1 {
				t.Fatalf("got %d problems, want exactly 1: %v", len(problems), problems)
			}
			if !strings.Contains(problems[0].Error(), tc.contains) {
				t.Errorf("problem %q does not contain %q", problems[0], tc.contains)
			}
		})
	}

	// The expressions real configs use must still compile against
	// the typed environments.
	clean := lintSimGateConfig(GamePhase{
		ID:       2,
		Name:     "Wildcard",
		Suppress: "len(Roster) < 8",
		Active:   true,
		AdvancementFilters: []GamePhaseAdvancementFilter{
			{
				Filter:     "ScoreboardRanking",
				Rule:       "drop the top",
				Mode:       GamePhaseAdvancementFilterModeExclude,
				SelectFrom: 1,
				SliceExpr:  "len(Roster) > 32 ? 14 : 7",
			},
			{
				Filter:     "ScoreboardRanking",
				Rule:       "take the rest",
				SelectFrom: 1,
				SliceExpr:  "4",
				When:       "len(Roster) >= 8 && Phases[0].Complete",
			},
		},
	})
	if problems := LintConfig(clean); len(problems) != 0 {
		t.Errorf("clean config reported problems: %v", problems)
	}
}

func TestLintSimulationDegenerateWildcard(t *testing.T) {
	// The exactly-8 reproduction: the wildcard excludes the top 7
	// from the board and takes up to 4 of what is left, so at
	// exactly 8 teams the wildcard round receives exactly one team.
	c := lintSimGateConfig(GamePhase{
		ID:          2,
		Name:        "Wildcard",
		Suppress:    "len(Roster) < 8",
		SuppressMsg: "Fewer than 8 teams: no wildcard round",
		AdvancementFilters: []GamePhaseAdvancementFilter{
			{
				Filter:     "ScoreboardRanking",
				Rule:       "drop the top 7",
				Mode:       GamePhaseAdvancementFilterModeExclude,
				SelectFrom: 1,
				SliceExpr:  "7",
			},
			{
				Filter:     "ScoreboardRanking",
				Rule:       "wildcard entrants",
				SelectFrom: 1,
				SliceExpr:  "4",
			},
		},
	})

	problems, _ := LintSimulation(c)
	if len(problems) != 1 {
		t.Fatalf("got %d problems, want exactly 1:\n%s", len(problems), lintProblemTexts(problems))
	}
	text := problems[0].Error()
	for _, want := range []string{`"Wildcard"`, "exactly one team", "roster size 8"} {
		if !strings.Contains(text, want) {
			t.Errorf("problem %q does not mention %q", text, want)
		}
	}
	if strings.Contains(text, "roster size 9") {
		t.Errorf("size 9 should be clean, problem was: %s", text)
	}
}

func TestLintSimulationNoEntrants(t *testing.T) {
	// A filter whose When can never hold means the phase advances
	// nobody: it can never complete, and everything behind it is
	// stuck.  The finding names every affected size once.
	c := lintSimGateConfig(GamePhase{
		ID:   2,
		Name: "Never",
		AdvancementFilters: []GamePhaseAdvancementFilter{{
			Filter:     "ScoreboardRanking",
			Rule:       "impossible",
			SelectFrom: 1,
			SliceExpr:  "4",
			When:       "1 == 2",
		}},
	})

	problems, _ := LintSimulation(c)
	if len(problems) != 1 {
		t.Fatalf("got %d problems, want exactly 1:\n%s", len(problems), lintProblemTexts(problems))
	}
	text := problems[0].Error()
	for _, want := range []string{`"Never"`, "advances no teams", "1, 2, 3"} {
		if !strings.Contains(text, want) {
			t.Errorf("problem %q does not mention %q", text, want)
		}
	}
}

func TestLintSimulationRuntimeCrash(t *testing.T) {
	// Scoreboard[3] is out of range while the seeding board holds
	// fewer than four rows, so the expression crashes at the small
	// sizes and works from 4 up.
	c := lintSimGateConfig(GamePhase{
		ID:   2,
		Name: "Crasher",
		AdvancementFilters: []GamePhaseAdvancementFilter{{
			Filter:     "ScoreboardRanking",
			Rule:       "board index",
			SelectFrom: 1,
			SliceExpr:  "2",
			When:       "Scoreboard[3].Rank >= 0",
		}},
	})

	problems, _ := LintSimulation(c)
	if len(problems) != 1 {
		t.Fatalf("got %d problems, want exactly 1:\n%s", len(problems), lintProblemTexts(problems))
	}
	text := problems[0].Error()
	for _, want := range []string{`"Crasher"`, "raised an error", "roster sizes 1, 2, 3"} {
		if !strings.Contains(text, want) {
			t.Errorf("problem %q does not mention %q", text, want)
		}
	}
}

func TestLintSimulationRolePhasesSkipped(t *testing.T) {
	// Synthetic teams carry no participation roles: the Showcase
	// phase and everything reading from it are noted, not flagged.
	c := lintSimGateConfig(
		GamePhase{
			ID:   2,
			Name: "Showcase",
			AdvancementFilters: []GamePhaseAdvancementFilter{{
				Filter: "ParticipationRole",
				Rule:   "Exhibition",
				Mode:   GamePhaseAdvancementFilterModeInclude,
			}},
		},
		GamePhase{
			ID:   3,
			Name: "Behind",
			AdvancementFilters: []GamePhaseAdvancementFilter{{
				Filter:     "ScoreboardRanking",
				Rule:       "from showcase",
				SelectFrom: 2,
				SliceExpr:  "2",
			}},
		},
	)

	problems, notes := LintSimulation(c)
	if len(problems) != 0 {
		t.Fatalf("role phases produced problems, want none:\n%s", lintProblemTexts(problems))
	}
	joined := strings.Join(notes, "\n")
	for _, want := range []string{`"Showcase"`, "participation role", `"Behind"`, "not simulated"} {
		if !strings.Contains(joined, want) {
			t.Errorf("notes do not mention %q:\n%s", want, joined)
		}
	}
}

// lintSimReadinessStub stands in for a filter with its own data
// dependency (the BESTNotebook shape): it reports itself not-ready and
// would select nobody against the synthetic database.
type lintSimReadinessStub struct{}

func (s *lintSimReadinessStub) Name() string { return "LintSimStub" }

func (s *lintSimReadinessStub) CanRun(context.Context, *AdvancementFilterContext) (bool, string, error) {
	return false, "no scores recorded", nil
}

func (s *lintSimReadinessStub) Apply(*AdvancementFilterContext, string, GamePhaseAdvancementFilterMode, string) error {
	return nil
}

func TestLintSimulationSubstitutesReadinessFilters(t *testing.T) {
	previous, existed := filters["LintSimStub"]
	RegisterAdvancementFilter("LintSimStub", &lintSimReadinessStub{})
	defer func() {
		if existed {
			filters["LintSimStub"] = previous
		} else {
			delete(filters, "LintSimStub")
		}
	}()

	c := lintSimGateConfig(GamePhase{
		ID:   2,
		Name: "Wildcard",
		AdvancementFilters: []GamePhaseAdvancementFilter{{
			Filter:     "LintSimStub",
			Rule:       "notebook entrants",
			SelectFrom: 1,
			SliceExpr:  "2",
		}},
	})

	problems, notes := LintSimulation(c)
	if len(problems) != 0 {
		t.Fatalf("substituted filter produced problems, want none:\n%s", lintProblemTexts(problems))
	}
	joined := strings.Join(notes, "\n")
	if !strings.Contains(joined, `"LintSimStub"`) || !strings.Contains(joined, "structural selection") {
		t.Errorf("notes do not disclose the substitution:\n%s", joined)
	}

	// The swap must not outlive the call.
	if _, ok := filters["LintSimStub"].(*lintSimReadinessStub); !ok {
		t.Error("the original filter was not restored after the simulation")
	}
}

func TestLintRedundancyNotes(t *testing.T) {
	c := Config{Game: Game{Phases: []GamePhase{
		{ID: 1, Name: "Seeding"},
		{ID: 2, Name: "Wildcard", Suppress: "len(Roster) < 8"},
		{ID: 3, Name: "Semifinals", AdvancementFilters: []GamePhaseAdvancementFilter{
			{
				Filter:     "ScoreboardRanking",
				Rule:       "wildcard winners",
				SelectFrom: 2,
				SliceExpr:  "1",
				When:       "len(Roster) >= 8",
			},
			{
				Filter:     "ScoreboardRanking",
				Rule:       "top seeding",
				SelectFrom: 1,
				SliceExpr:  "7",
				When:       "len(Roster) >= 4",
			},
		}},
	}}}

	notes := LintRedundancyNotes(c)
	if len(notes) != 1 {
		t.Fatalf("got %d notes, want exactly 1: %v", len(notes), notes)
	}
	for _, want := range []string{"wildcard winners", "Wildcard", "derived automatically"} {
		if !strings.Contains(notes[0], want) {
			t.Errorf("note %q does not mention %q", notes[0], want)
		}
	}
}
