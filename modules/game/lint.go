package game

import (
	"fmt"

	"github.com/expr-lang/expr"

	"github.com/gizmo-platform/gameday/modules"
	"github.com/gizmo-platform/gameday/pkg/schedgen"
)

// LintConfig validates a game setup config without touching the
// database.  It mirrors the checks that would otherwise surface as
// runtime errors during scheduling and advancement: every expr
// expression must compile, every referenced advancement filter must
// be registered, every referenced source phase must exist, and every
// referenced schedule generator and tie-breaker must be registered.
// A nil or empty slice means the config is valid.
func LintConfig(c Config) []error {
	var problems []error

	report := func(format string, args ...any) {
		problems = append(problems, fmt.Errorf(format, args...))
	}

	// The compile is typed against the environment each expression
	// runs with: Suppress and When are evaluated against a
	// WhenContext and must yield a bool, and SliceExpr runs against
	// an *AdvancementFilterContext (the pointer mirrors how
	// ScoreboardAdvancement passes it) and must yield an int.  A
	// typo'd identifier or a wrong result type is therefore a lint
	// problem rather than a crash on the first schedule generation
	// that evaluates the expression.
	compileExpr := func(label, e string, env any, resultType expr.Option) {
		if e == "" {
			return
		}
		if _, err := expr.Compile(e, expr.Env(env), resultType); err != nil {
			report("%s: expression does not compile: %s: %v", label, e, err)
		}
	}

	phaseByID := make(map[uint]GamePhase, len(c.Game.Phases))
	seenPhases := make(map[uint]bool, len(c.Game.Phases))
	for _, phase := range c.Game.Phases {
		if seenPhases[phase.ID] {
			report("phase ID %d is used more than once", phase.ID)
		}
		seenPhases[phase.ID] = true
		phaseByID[phase.ID] = phase
	}

	for _, phase := range c.Game.Phases {
		label := fmt.Sprintf("phase %q (ID %d)", phase.Name, phase.ID)

		if phase.ScheduleType != "" {
			if _, err := schedgen.GetConfig(phase.ScheduleType); err != nil {
				report("%s: unknown ScheduleType %q", label, phase.ScheduleType)
			}
		}

		if phase.TieBreaker != "" {
			if _, ok := modules.GetTieBreaker(phase.TieBreaker); !ok {
				report("%s: unknown TieBreaker %q", label, phase.TieBreaker)
			}
		}

		if !ValidPhaseRole(phase.Role) {
			report("%s: unknown Role %q", label, phase.Role)
		}

		switch phase.ScoreSummation {
		case "", "Total", "AverageWithMulligan":
		default:
			report("%s: unknown ScoreSummation %q", label, phase.ScoreSummation)
		}

		compileExpr(label+" Suppress", phase.Suppress, WhenContext{}, expr.AsBool())

		for _, filter := range phase.AdvancementFilters {
			flabel := fmt.Sprintf("%s filter %q (rule %q)", label, filter.Filter, filter.Rule)

			if f, ok := filters[filter.Filter]; !ok {
				report("%s: advancement filter %q is not registered", label, filter.Filter)
			} else if lint, ok := f.(AdvancementFilterRuleLint); ok {
				if err := lint.LintRule(filter.Rule); err != nil {
					report("%s: %v", flabel, err)
				}
			}

			if filter.SelectFrom != 0 {
				if _, ok := phaseByID[filter.SelectFrom]; !ok {
					report("%s: SelectFrom phase ID %d does not exist", flabel, filter.SelectFrom)
				}
			}

			compileExpr(flabel+" SliceExpr", filter.SliceExpr, &AdvancementFilterContext{}, expr.AsInt())
			compileExpr(flabel+" When", filter.When, WhenContext{}, expr.AsBool())
		}
	}

	return problems
}
