package game

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"sort"
	"strings"

	"github.com/expr-lang/expr"
	"github.com/flosch/pongo2/v6"
	"gorm.io/gorm"

	"github.com/gizmo-platform/gameday/modules/team"
)

// WhenPhaseState is the per-phase state made visible to a When
// expression.  The Phases slice in WhenContext is positional (in the
// same order as the phases list the game config was uploaded with),
// so Phases[N] is the Nth phase, zero-indexed.
type WhenPhaseState struct {
	ID       uint
	Name     string
	Active   bool
	Frozen   bool
	Complete bool
}

// WhenContext is the value handed to expr.Run when evaluating a phase
// When expression.  Phases is the positional phase list, Roster is the
// team roster keyed by team ID (the whole field's roster on a
// whole-field pass, only that division's teams on a division pass),
// Scoreboard is the scoreboard of the phase referenced by this phase's
// first advancement filter (or of the active phase when there are
// none), and Division is the division being evaluated (empty string
// for the whole field).
type WhenContext struct {
	Phases     []WhenPhaseState
	Roster     map[uint]team.Team
	Scoreboard []RankingRow
	Division   string
}

// phaseCompletionStates reports, for each phase, whether every one of
// its placements is in a terminal state and at least one placement
// exists.
func (m *Module) phaseCompletionStates(ctx context.Context, phases []GamePhase) (map[uint]bool, error) {
	phaseComplete := make(map[uint]bool)
	for _, phase := range phases {
		completed, err1 := gorm.G[MatchPlacement](m.db.DB).
			Where(&MatchPlacement{PhaseID: phase.ID}).
			Where("state in (?)", []MatchState{
				MatchStateComplete,
				MatchStateNoShow,
				MatchStateDisqualified,
			}).
			Count(ctx, "*")
		if err1 != nil {
			return nil, err1
		}
		count, err2 := gorm.G[MatchPlacement](m.db.DB).
			Where(&MatchPlacement{PhaseID: phase.ID}).
			Where("state not in (?)", []MatchState{
				MatchStateComplete,
				MatchStateNoShow,
				MatchStateDisqualified,
			}).
			Count(ctx, "*")
		if err2 != nil {
			return nil, err2
		}
		phaseComplete[phase.ID] = (count == 0) && (completed > 0)
		slog.Debug("Phase completion state", "phase_id", phase.ID, "playable", count, "completed", completed)
	}
	return phaseComplete, nil
}

// whenDivisions returns the set of division names a phase's When
// condition must be evaluated against.  A division-aware phase is
// evaluated once per configured division; any other phase is evaluated
// once against the whole field (the empty string).
func (m *Module) whenDivisions(ctx context.Context, phase GamePhase) ([]string, error) {
	if !phase.DivisionAware {
		return []string{""}, nil
	}
	divisions, err := gorm.G[team.Division](m.db.DB).Order("id ASC").Find(ctx)
	if err != nil {
		return nil, err
	}
	out := []string{}
	for _, division := range divisions {
		out = append(out, division.Name)
	}
	return out, nil
}

// whenSuppressed evaluates a single phase's Suppress expression for one
// division.  A phase's When expression is a suppression condition: it
// reports true when the phase should be suppressed (hidden from the
// schedule and rejected server-side), false when the phase runs
// normally.  An empty Suppress expression never suppresses.  The
// scoreboard made visible to the expression is sourced from the phase's
// first advancement filter, falling back to the active phase.
func (m *Module) whenSuppressed(ctx context.Context, phase GamePhase, phases []GamePhase, phaseComplete map[uint]bool, teams []team.Team, division string) (bool, error) {
	if phase.Suppress == "" {
		return false, nil
	}

	selectFrom := uint(0)
	filters, err := gorm.G[GamePhaseAdvancementFilter](m.db.DB).
		Where(&GamePhaseAdvancementFilter{GamePhaseID: phase.ID}).
		Find(ctx)
	if err != nil {
		return false, err
	}
	if len(filters) > 0 {
		selectFrom = filters[0].SelectFrom
	}

	scoreboard := []RankingRow{}
	if selectFrom != 0 {
		scoreboard, err = m.scoreboardRankings(ctx, selectFrom, division)
		if err != nil {
			return false, err
		}
	} else {
		activeCount, err := gorm.G[GamePhase](m.db.DB).Where("active = true").Count(ctx, "*")
		if err != nil {
			return false, err
		}
		if activeCount > 0 {
			scoreboard, err = m.scoreboardRankings(ctx, 0, division)
			if err != nil {
				return false, err
			}
		}
	}

	wctx := WhenContext{
		Phases:     phaseStates(phases, phaseComplete),
		Roster:     makeRoster(rosterForDivision(teams, division)),
		Scoreboard: scoreboard,
		Division:   division,
	}

	return evalWhen(phase.Suppress, wctx, fmt.Sprintf("Suppress expression on phase %q", phase.Name))
}

// phaseStates projects a phase list and completion map into the
// WhenPhaseState slice exposed to When expressions as Phases.
func phaseStates(phases []GamePhase, phaseComplete map[uint]bool) []WhenPhaseState {
	phaseStates := make([]WhenPhaseState, 0, len(phases))
	for _, p := range phases {
		phaseStates = append(phaseStates, WhenPhaseState{
			ID:       p.ID,
			Name:     p.Name,
			Active:   p.Active,
			Frozen:   p.Frozen,
			Complete: phaseComplete[p.ID],
		})
	}
	return phaseStates
}

// rosterForDivision returns the teams visible to expressions for one
// evaluation: the full roster for a whole-field pass (an empty
// division), or only that division's teams on a division pass.  It
// makes len(Roster) in a Suppress, When, or SliceExpr expression answer
// for the division being scheduled on a division-aware phase.
func rosterForDivision(teams []team.Team, division string) []team.Team {
	if division == "" {
		return teams
	}
	out := make([]team.Team, 0, len(teams))
	for _, t := range teams {
		if t.Division.Name == division {
			out = append(out, t)
		}
	}
	return out
}

// makeRoster builds the Roster map exposed to When expressions from a
// team slice, keyed by team ID.
func makeRoster(teams []team.Team) map[uint]team.Team {
	roster := make(map[uint]team.Team, len(teams))
	for _, t := range teams {
		roster[t.ID] = t
	}
	return roster
}

// evalWhen compiles and runs a When expression against the supplied
// context and reports the boolean result.  An empty expression is
// always satisfied.  The label argument identifies the subject (phase
// or filter) in log and error messages.
func evalWhen(whenExpr string, wctx WhenContext, label string) (bool, error) {
	if whenExpr == "" {
		return true, nil
	}
	e, err := expr.Compile(whenExpr)
	if err != nil {
		slog.Error("Could not compile When expression", "label", label, "expr", whenExpr, "error", err)
		return false, err
	}
	out, err := expr.Run(e, wctx)
	if err != nil {
		slog.Error("Error executing When expression", "label", label, "expr", whenExpr, "error", err)
		return false, err
	}
	satisfied, ok := out.(bool)
	if !ok {
		return false, fmt.Errorf("%s did not evaluate to a boolean", label)
	}
	return satisfied, nil
}

// phaseSuppression is one phase's suppression state, measured per
// division.  A division-aware phase is measured once per division, so
// its condition may hold for some divisions and not others; any other
// phase is measured once against the whole field and therefore has at
// most the empty-string entry.
type phaseSuppression struct {
	// suppressedDivisions holds the divisions (the empty string being
	// the whole field) whose Suppress condition currently holds.
	suppressedDivisions map[string]bool
	// fully is true only when the condition holds for every division
	// the phase would run on.  That, and not merely holding for one
	// division, is what leaves a phase with nothing to schedule.
	fully bool
	// msg is the phase's configured suppression message.
	msg string
}

// suppressed reports whether the phase is suppressed for one division.
func (p phaseSuppression) suppressed(division string) bool {
	return p.suppressedDivisions[division]
}

// names lists the suppressed divisions in order, for logs and operator
// messages.
func (p phaseSuppression) names() []string {
	names := make([]string, 0, len(p.suppressedDivisions))
	for division := range p.suppressedDivisions {
		names = append(names, division)
	}
	sort.Strings(names)
	return names
}

// note phrases the suppression state for an operator: the configured
// message alone when the whole phase is suppressed, otherwise the
// message attributed to the divisions that are, so a round that covers
// part of the field says so.  Empty when nothing is suppressed.
func (p phaseSuppression) note() string {
	if len(p.suppressedDivisions) == 0 {
		return ""
	}
	if p.fully {
		return p.msg
	}
	return strings.Join(p.names(), ", ") + ": " + p.reason()
}

// noteFor phrases the suppression of one division, for the pages that
// skip a division and say why.
func (p phaseSuppression) noteFor(division string) string {
	if division == "" {
		division = "the whole field"
	}
	return division + ": " + p.reason()
}

// reason is the configured suppression message, falling back to a plain
// statement for a phase that suppresses itself without explaining.
func (p phaseSuppression) reason() string {
	if p.msg == "" {
		return "this round does not run"
	}
	return p.msg
}

// suppressionSnapshot loads the phase list and completion states a
// suppression verdict is measured against, so a handler that gates an
// action and then goes on to schedule measures both against one
// snapshot.
func (m *Module) suppressionSnapshot(ctx context.Context) ([]GamePhase, map[uint]bool, error) {
	phases, err := gorm.G[GamePhase](m.db.DB).Find(ctx)
	if err != nil {
		return nil, nil, err
	}
	phaseComplete, err := m.phaseCompletionStates(ctx, phases)
	if err != nil {
		return nil, nil, err
	}
	return phases, phaseComplete, nil
}

// phaseSuppression evaluates a phase's Suppress expression for every
// division the phase runs on.  A phase with no Suppress expression is
// never suppressed.  A division-aware phase counts as unschedulable
// only once every division is suppressed: a small division that trips
// the condition must not hide a round the rest of the field still
// plays, which is what used to strand the phase with no way to generate
// it at all.
func (m *Module) phaseSuppression(ctx context.Context, phase GamePhase, phases []GamePhase, phaseComplete map[uint]bool, teams []team.Team) (phaseSuppression, error) {
	sup := phaseSuppression{
		suppressedDivisions: map[string]bool{},
		msg:                 phase.SuppressMsg,
	}
	if phase.Suppress == "" {
		return sup, nil
	}
	divisions, err := m.whenDivisions(ctx, phase)
	if err != nil {
		return sup, err
	}
	for _, division := range divisions {
		ok, err := m.whenSuppressed(ctx, phase, phases, phaseComplete, teams, division)
		if err != nil {
			return sup, err
		}
		if ok {
			sup.suppressedDivisions[division] = true
		}
	}
	sup.fully = len(sup.suppressedDivisions) == len(divisions)
	return sup, nil
}

// whenStates evaluates the suppression condition (Suppress) of every
// phase and returns, per phase ID, whether the phase is currently
// schedulable (not suppressed) and the message to display while it is
// suppressed.  A division-aware phase is schedulable while at least one
// division is unsuppressed; while only some divisions are suppressed
// the message names them.
func (m *Module) whenStates(ctx context.Context, phases []GamePhase, phaseComplete map[uint]bool, teams []team.Team) (map[uint]bool, map[uint]string, error) {
	active := make(map[uint]bool)
	msgs := make(map[uint]string)
	for _, phase := range phases {
		if phase.Suppress == "" {
			active[phase.ID] = true
			continue
		}
		sup, err := m.phaseSuppression(ctx, phase, phases, phaseComplete, teams)
		if err != nil {
			return nil, nil, err
		}
		active[phase.ID] = !sup.fully
		msgs[phase.ID] = sup.note()
	}
	return active, msgs, nil
}

// whenGate enforces a phase's suppression condition (Suppress) on the
// scheduling actions themselves, closing the vector of hitting the
// preview or accept endpoints directly while the phase is suppressed.
// A division-aware phase is blocked only once every division is
// suppressed; the verdict is returned either way so a caller that goes
// on to schedule can leave out the divisions the condition does cover.
// It renders an error page and reports true when the request should be
// aborted; false when the action may proceed.
func (m *Module) whenGate(w http.ResponseWriter, r *http.Request, phase GamePhase, teams []team.Team) (bool, phaseSuppression) {
	if phase.Suppress == "" {
		return false, phaseSuppression{suppressedDivisions: map[string]bool{}}
	}
	phases, phaseComplete, err := m.suppressionSnapshot(r.Context())
	if err != nil {
		slog.Error("Error loading phases for When gate", "error", err)
		m.ws.DoTemplate(w, r, "errors/internal.p2", pongo2.Context{"error": err})
		return true, phaseSuppression{}
	}
	sup, err := m.phaseSuppression(r.Context(), phase, phases, phaseComplete, teams)
	if err != nil {
		slog.Error("Error evaluating suppression condition", "phase", phase.ID, "error", err)
		m.ws.DoTemplate(w, r, "errors/internal.p2", pongo2.Context{"error": err})
		return true, phaseSuppression{}
	}
	if !sup.fully {
		if len(sup.suppressedDivisions) > 0 {
			slog.Info("Phase suppressed for some divisions only, scheduling the rest",
				"phase", phase.ID, "divisions", sup.names())
		}
		return false, sup
	}
	slog.Info("Phase suppressed, blocking schedule action", "phase", phase.ID, "divisions", sup.names())
	m.ws.DoTemplate(w, r, "errors/internal.p2", pongo2.Context{"error": fmt.Errorf("phase %q is currently suppressed", phase.Name)})
	return true, sup
}

// teamsExcludingSuppressedDivisions drops the teams belonging to the
// divisions a phase is suppressed for, so a division-aware round is
// scheduled only for the divisions that actually play it.  The team
// list drives both the generator's team count and the candidate rows it
// produces, so a suppressed division has to leave before either is
// computed.
func teamsExcludingSuppressedDivisions(teams []team.Team, sup phaseSuppression) []team.Team {
	if len(sup.suppressedDivisions) == 0 {
		return teams
	}
	out := make([]team.Team, 0, len(teams))
	for _, t := range teams {
		if sup.suppressed(t.Division.Name) {
			continue
		}
		out = append(out, t)
	}
	return out
}
