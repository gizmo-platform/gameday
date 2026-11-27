package game_test

import (
	"strings"
	"testing"

	"github.com/gizmo-platform/gameday/modules/game"
)

// participationRoleLintProblems lints a single-phase config whose one
// advancement filter is a ParticipationRole filter with the given
// rule.
func participationRoleLintProblems(rule string, mode game.GamePhaseAdvancementFilterMode) []error {
	cfg := game.Config{}
	cfg.Game.Phases = []game.GamePhase{{
		Name:           "seeding",
		ID:             1,
		ScoreSummation: "Total",
		ScheduleType:   "RandomSeeding",
		AdvancementFilters: []game.GamePhaseAdvancementFilter{{
			Filter: "ParticipationRole",
			Rule:   rule,
			Mode:   mode,
		}},
	}}
	return game.LintConfig(cfg)
}

// TestLintParticipationRoleRuleValid confirms valid role lists pass
// the rule lint, including the Standard token for the default state.
func TestLintParticipationRoleRuleValid(t *testing.T) {
	for _, rule := range []string{"Exhibition", "Exhibition,NonAdvancing", "Standard", " Exhibition "} {
		problems := participationRoleLintProblems(rule, game.GamePhaseAdvancementFilterModeExclude)
		if len(problems) != 0 {
			t.Errorf("rule %q produced problems: %v", rule, problems)
		}
	}
}

// TestLintParticipationRoleRuleBroken confirms role typos and empty
// rules fail `debug game lint` instead of the first schedule
// generation.
func TestLintParticipationRoleRuleBroken(t *testing.T) {
	cases := []struct {
		rule string
		want string
	}{
		{"Bogus", `unknown role "Bogus"`},
		{"Exhibition,Bogus", `unknown role "Bogus"`},
		{"", "must name at least one role"},
	}
	for _, tc := range cases {
		problems := participationRoleLintProblems(tc.rule, game.GamePhaseAdvancementFilterModeExclude)
		var found bool
		for _, p := range problems {
			if strings.Contains(p.Error(), tc.want) {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("rule %q: expected problem containing %q, got: %v", tc.rule, tc.want, problems)
		}
	}
}
