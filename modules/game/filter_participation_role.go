package game

import (
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/gizmo-platform/gameday/modules/team"
)

func init() {
	f := new(ParticipationRoleAdvancement)
	RegisterAdvancementFilter(f.Name(), f)
}

// ParticipationRoleAdvancement selects teams by their participation
// role (see the team module's roles.go).  The rule is a
// comma-separated list of role tokens, e.g. "Exhibition,NonAdvancing";
// "Standard" names the default (no role assigned).  In include mode
// it adds the matching teams to the candidates; in exclude mode it
// removes them, which is how an advancing phase drops exhibition and
// non-advancing teams:
//
//	{Filter: ParticipationRole, Rule: "Exhibition,NonAdvancing", Mode: exclude}
//
// The filter works at any SelectFrom: roster-sourced phases match
// against the pool, and scoreboard-fed phases match the remaining
// field the same way.  Nothing acts on a role unless a phase
// configures this filter.
type ParticipationRoleAdvancement struct{}

func (p *ParticipationRoleAdvancement) Name() string { return "ParticipationRole" }

// parseParticipationRoleRule resolves a filter rule into the set of
// roles it names. Blank parts are ignored so a trailing comma is not
// an authoring error; naming no role at all is.
func parseParticipationRoleRule(rule string) (map[team.ParticipationRole]bool, error) {
	roles := map[team.ParticipationRole]bool{}
	for _, part := range strings.Split(rule, ",") {
		name := strings.TrimSpace(part)
		if name == "" {
			continue
		}
		role, ok := team.ParseParticipationRole(name)
		if !ok {
			return nil, fmt.Errorf("participation role filter: unknown role %q", name)
		}
		roles[role] = true
	}
	if len(roles) == 0 {
		return nil, errors.New("participation role filter rule must name at least one role")
	}
	return roles, nil
}

func (p *ParticipationRoleAdvancement) Apply(sctx *AdvancementFilterContext, rule string, mode GamePhaseAdvancementFilterMode, sExpr string) error {
	roles, err := parseParticipationRoleRule(rule)
	if err != nil {
		return err
	}

	for _, t := range sctx.Pool() {
		if !roles[t.Role] {
			continue
		}
		switch mode {
		case GamePhaseAdvancementFilterModeInclude:
			sctx.Candidates[t.ID] = t
			sctx.Determinations = append(sctx.Determinations, AdvancementDeterminationResult{
				Filter: p.Name(),
				Rule:   rule,
				Team:   t,
				Result: AdvancementDeterminationAccept,
				Reason: fmt.Sprintf("Team has participation role %q", t.Role),
			})
		case GamePhaseAdvancementFilterModeExclude:
			delete(sctx.Candidates, t.ID)
			sctx.Determinations = append(sctx.Determinations, AdvancementDeterminationResult{
				Filter: p.Name(),
				Rule:   rule,
				Team:   t,
				Result: AdvancementDeterminationReject,
				Reason: fmt.Sprintf("Team has participation role %q", t.Role),
			})
		default:
			slog.Error("Unknown advancement filter mode", "mode", mode)
			return nil
		}
	}

	return nil
}

// LintRule reports whether the rule names only roles the registry
// knows about, so a typo fails `debug game lint` instead of the first
// schedule generation that runs the filter.
func (p *ParticipationRoleAdvancement) LintRule(rule string) error {
	_, err := parseParticipationRoleRule(rule)
	return err
}
