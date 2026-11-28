package game

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/expr-lang/expr"

	"github.com/gizmo-platform/gameday/modules/team"
	"github.com/gizmo-platform/gameday/pkg/db"
)

// lintSimRosterCeiling is the largest synthetic roster the simulation
// builds.  Sweep sizes come from the numbers an author wrote into
// Suppress, When, and SliceExpr expressions; a config that mentions a
// far larger number gets a note about the unverified range instead of
// a huge database.
const lintSimRosterCeiling = 128

// LintSimulation walks the config's advancement chain against
// synthetic data at a sweep of roster sizes and reports the structural
// defects that static checking cannot see: a round that would receive
// exactly one team (a degenerate matchup at a suppression boundary),
// a round that would receive nobody (it can never complete, so every
// phase behind it stays blocked), and expressions that crash at a
// particular roster size.  Findings that recur across sizes collapse
// into one problem naming every affected size.
//
// For each size the simulation builds a throwaway database with that
// many teams, then plays the phases in dependency order: a phase's
// filters run against the real advancement code, and when it advances
// teams the simulation synthesizes completed placements and distinct
// scores for them and freezes the phase, so the next phase reads a
// plausible board.  Suppressed phases are skipped silently (that is
// suppression working), a filter whose When is false is skipped by the
// normal code path, and filters that consult their own module's data
// (anything implementing AdvancementFilterReadiness, e.g.
// BESTNotebook) run with structural selection so the synthetic
// database's missing scores cannot hide a size-boundary defect — each
// substitution surfaces as a note.  Participation-role include filters
// are not simulated (synthetic teams carry no roles); those phases and
// everything reading from them are noted and skipped.
//
// The simulation models one whole-field pass per phase: division
// sweeps are a later round.  Callers should only run it on a config
// LintConfig reports clean; undefined IDs or duplicate phases are not
// defended against here.  The second return value holds the
// informational notes, which should not affect the caller's exit
// status.
func LintSimulation(c Config) ([]error, []string) {
	if len(c.Game.Phases) == 0 {
		return nil, nil
	}

	sizes, capped := lintSweepSizes(c)

	restore, substituted := lintSubstituteReadinessFilters()
	defer restore()

	noteSet := map[string]struct{}{}
	for _, name := range substituted {
		noteSet[fmt.Sprintf("filter %q runs with structural selection in the simulation: it takes its SliceExpr count from the remaining field instead of consulting its own module's data", name)] = struct{}{}
	}

	type finding struct {
		problem lintSimProblem
		sizes   map[int]bool
	}
	table := map[string]*finding{}

	for _, size := range sizes {
		problems, notes, err := lintSimulateAtSize(c, size)
		if err != nil {
			return []error{fmt.Errorf("advancement simulation could not run at roster size %d: %w", size, err)}, lintSortedNotes(noteSet)
		}
		for _, p := range problems {
			// Runtime error text carries the size-specific detail
			// (an array length, an index), so identical crashes at
			// different sizes would key apart.  Digits are masked
			// for the merge; the first occurrence renders.
			key := p.phase + "\x00" + p.kind + "\x00" + lintNumberRE.ReplaceAllString(p.detail, "#")
			f := table[key]
			if f == nil {
				f = &finding{problem: p, sizes: map[int]bool{}}
				table[key] = f
			}
			f.sizes[size] = true
		}
		for _, note := range notes {
			noteSet[note] = struct{}{}
		}
	}

	var rendered []string
	for _, f := range table {
		sizeList := lintSizeList(f.sizes)
		switch f.problem.kind {
		case lintProblemDegenerate:
			rendered = append(rendered, fmt.Sprintf("phase %q advances exactly one team at %s: a one-team round has no contest; suppress the phase at these sizes or adjust the cutoffs", f.problem.phase, sizeList))
		case lintProblemNoEntrants:
			rendered = append(rendered, fmt.Sprintf("phase %q advances no teams at %s: it can never complete, and every phase that reads from it stays blocked behind it", f.problem.phase, sizeList))
		case lintProblemRuntime:
			rendered = append(rendered, fmt.Sprintf("phase %q %s at %s", f.problem.phase, f.problem.detail, sizeList))
		case lintProblemWedge:
			rendered = append(rendered, fmt.Sprintf("phase %q cannot start at %s even though every source phase was simulated to completion: %s", f.problem.phase, sizeList, f.problem.detail))
		}
	}
	sort.Strings(rendered)

	var problems []error
	for _, r := range rendered {
		problems = append(problems, fmt.Errorf("%s", r))
	}
	if capped {
		problems = append(problems, fmt.Errorf("the advancement simulation does not build rosters larger than %d: this config mentions larger numbers, and those sizes went unverified", lintSimRosterCeiling))
	}
	return problems, lintSortedNotes(noteSet)
}

// LintRedundancyNotes reports filter When conditions that read like a
// hand-written mirror of the suppression of the filter's own source
// phase.  Suppression of a source phase now skips the filters that
// read from it automatically, so such a mirror is redundant unless it
// gates something the source's Suppress does not cover.  Notes never
// fail a lint.
func LintRedundancyNotes(c Config) []string {
	var notes []string
	byID := make(map[uint]GamePhase, len(c.Game.Phases))
	for _, phase := range c.Game.Phases {
		byID[phase.ID] = phase
	}
	for _, phase := range c.Game.Phases {
		for _, filter := range phase.AdvancementFilters {
			if filter.When == "" || filter.SelectFrom == 0 {
				continue
			}
			src, ok := byID[filter.SelectFrom]
			if !ok || src.Suppress == "" {
				continue
			}
			notes = append(notes, fmt.Sprintf(
				"phase %q filter %q (rule %q): its When looks like a mirror of source phase %q's Suppress; suppression of a source phase is derived automatically now, so the When is redundant unless it gates something else",
				phase.Name, filter.Filter, filter.Rule, src.Name))
		}
	}
	return notes
}

// lintSweepSizes collects the roster sizes to simulate: every number
// mentioned anywhere in the config's expressions plus its neighbors
// (the boundary and the size on each side of it), unioned with a
// small default.  Sizes beyond the ceiling are dropped and reported.
func lintSweepSizes(c Config) ([]int, bool) {
	sizes := map[int]bool{}
	capped := false
	consider := func(e string) {
		for _, match := range lintNumberRE.FindAllString(e, -1) {
			v, err := strconv.Atoi(match)
			if err != nil {
				continue
			}
			for _, delta := range []int{v - 1, v, v + 1} {
				if delta < 1 {
					continue
				}
				if delta > lintSimRosterCeiling {
					capped = true
					continue
				}
				sizes[delta] = true
			}
		}
	}
	for _, phase := range c.Game.Phases {
		consider(phase.Suppress)
		for _, filter := range phase.AdvancementFilters {
			consider(filter.When)
			consider(filter.SliceExpr)
		}
	}
	sizes[1], sizes[2], sizes[3] = true, true, true

	out := make([]int, 0, len(sizes))
	for s := range sizes {
		out = append(out, s)
	}
	sort.Ints(out)
	return out, capped
}

// lintNumberRE finds the integer literals in an expression: sweep
// sizes are built from them, and they are masked out of runtime error
// text so the same crash at several sizes merges into one finding.
var lintNumberRE = regexp.MustCompile(`\d+`)

const (
	lintProblemDegenerate = "degenerate"
	lintProblemNoEntrants = "no-entrants"
	lintProblemRuntime    = "runtime"
	lintProblemWedge      = "wedge"
)

// lintSimProblem is a structural finding tagged with the phase that
// produced it; the classification decides the rendered sentence and
// the sizes are merged across the sweep afterwards.
type lintSimProblem struct {
	phase  string
	kind   string
	detail string
}

func lintSizeList(sizes map[int]bool) string {
	list := make([]int, 0, len(sizes))
	for s := range sizes {
		list = append(list, s)
	}
	sort.Ints(list)
	parts := make([]string, 0, len(list))
	for _, s := range list {
		parts = append(parts, strconv.Itoa(s))
	}
	if len(list) == 1 {
		return "roster size " + parts[0]
	}
	return "roster sizes " + strings.Join(parts, ", ")
}

func lintSortedNotes(notes map[string]struct{}) []string {
	out := make([]string, 0, len(notes))
	for note := range notes {
		out = append(out, note)
	}
	sort.Strings(out)
	return out
}

// lintSimulateAtSize builds one throwaway world (a temporary database
// with a roster of the given size and the config's phases and filters
// installed) and plays the advancement chain through it once.
func lintSimulateAtSize(c Config, size int) ([]lintSimProblem, []string, error) {
	dir, err := os.MkdirTemp("", "gameday-lint-sim")
	if err != nil {
		return nil, nil, err
	}
	defer os.RemoveAll(dir)

	d, err := db.New(db.WithPath(filepath.Join(dir, "lint-sim.db")))
	if err != nil {
		return nil, nil, err
	}
	if err := d.AutoMigrate(
		team.Division{},
		team.Region{},
		team.Team{},
		FieldPosition{},
		Field{},
		GamePhase{},
		GamePhaseAdvancementFilter{},
		MatchPlacement{},
		MatchScore{},
	); err != nil {
		return nil, nil, err
	}

	phases := lintSimPhases(c)
	for i := range phases {
		row := phases[i]
		row.AdvancementFilters = nil
		if err := d.Create(&row).Error; err != nil {
			return nil, nil, err
		}
		for _, filter := range phases[i].AdvancementFilters {
			if err := d.Create(&filter).Error; err != nil {
				return nil, nil, err
			}
		}
	}

	r := &lintSimRunner{
		m:      &Module{db: d},
		d:      d,
		ctx:    context.Background(),
		size:   size,
		phases: phases,
	}
	if err := r.seed(); err != nil {
		return nil, nil, err
	}
	if err := r.run(); err != nil {
		return nil, nil, err
	}
	return r.problems, r.notes, nil
}

// lintSimPhases projects the authored config into the rows the
// simulation installs.  Runtime operating state is not part of the
// simulation's starting world: phases start unfrozen and inactive, and
// the simulation freezes each one as it completes it.  Division
// awareness and tie-breakers are stripped: the simulation runs one
// whole-field pass, and a tie-breaker would consult its own module's
// tables (BEST scores), which do not exist here — and the synthetic
// scores are distinct, so no tie ever forms to need one.
func lintSimPhases(c Config) []GamePhase {
	phases := make([]GamePhase, 0, len(c.Game.Phases))
	nextFilterID := uint(1)
	for _, phase := range c.Game.Phases {
		sim := phase
		sim.Active = false
		sim.Frozen = false
		sim.HideScores = false
		sim.DivisionAware = false
		sim.TieBreaker = ""
		sim.AdvancementFilters = nil
		for _, filter := range phase.AdvancementFilters {
			row := filter
			row.ID = nextFilterID
			nextFilterID++
			row.GamePhaseID = sim.ID
			sim.AdvancementFilters = append(sim.AdvancementFilters, row)
		}
		phases = append(phases, sim)
	}
	return phases
}

// lintSimRunner plays one roster size.  It drives the same methods
// the schedule UI drives (phaseSchedulable, whenSuppressed,
// runAdvancementFilters, phaseSequence), so what the simulation sees
// is the real advancement code path, not a re-implementation.
type lintSimRunner struct {
	m      *Module
	d      *db.DB
	ctx    context.Context
	size   int
	teams  []team.Team
	phases []GamePhase

	problems []lintSimProblem
	notes    []string
}

func (r *lintSimRunner) seed() error {
	division := team.Division{Name: "Open"}
	if err := r.d.Create(&division).Error; err != nil {
		return err
	}
	region := team.Region{Name: "Simulation"}
	if err := r.d.Create(&region).Error; err != nil {
		return err
	}
	for i := 1; i <= r.size; i++ {
		t := team.Team{
			Name:       fmt.Sprintf("Team %03d", i),
			Number:     1000 + i,
			DivisionID: division.ID,
			RegionID:   region.ID,
		}
		if err := r.d.Create(&t).Error; err != nil {
			return err
		}
		r.teams = append(r.teams, t)
	}
	return nil
}

func (r *lintSimRunner) problem(phase, kind, detail string) {
	r.problems = append(r.problems, lintSimProblem{phase: phase, kind: kind, detail: detail})
}

func (r *lintSimRunner) note(format string, args ...any) {
	r.notes = append(r.notes, fmt.Sprintf(format, args...))
}

func (r *lintSimRunner) run() error {
	seq, err := r.m.phaseSequence(r.ctx, r.phases)
	if err != nil {
		return err
	}
	complete := make(map[uint]bool, len(r.phases))
	byID := make(map[uint]*GamePhase, len(r.phases))
	for i := range r.phases {
		byID[r.phases[i].ID] = &r.phases[i]
	}
	// skipped holds why a phase is out of the simulation, so its
	// dependents are skipped with it instead of each rediscovering
	// (and re-reporting) the wedge.
	skipped := map[uint]string{}

	for _, phase := range seq {
		if why, bad := lintSkippedSourceReason(phase, r.phases, skipped); bad {
			skipped[phase.ID] = why
			r.note("phase %q is not simulated: %s", phase.Name, why)
			continue
		}
		if lintPhaseNeedsRoles(phase) {
			why := "it advances teams by participation role, which the simulation does not model"
			skipped[phase.ID] = why
			r.note("phase %q is not simulated: %s", phase.Name, why)
			continue
		}

		suppressed, err := r.m.whenSuppressed(r.ctx, phase, r.phases, complete, r.teams, "")
		if err != nil {
			r.problem(phase.Name, lintProblemRuntime, fmt.Sprintf("Suppress expression %q raised an error: %v", phase.Suppress, err))
			skipped[phase.ID] = "its Suppress expression crashed"
			continue
		}
		if suppressed {
			continue
		}

		verdict, err := r.m.phaseSchedulable(r.ctx, phase, r.phases, complete, r.teams)
		if err != nil {
			r.problem(phase.Name, lintProblemRuntime, fmt.Sprintf("advancement readiness raised an error: %v", err))
			skipped[phase.ID] = "its readiness check crashed"
			continue
		}
		if !verdict.CanRun {
			var structural []string
			for _, reason := range verdict.Reasons {
				if strings.Contains(reason, "must be complete and frozen first") ||
					strings.Contains(reason, "no longer exists") {
					structural = append(structural, reason)
					continue
				}
				// A filter's own readiness verdict answers a
				// data-availability question the synthetic database
				// cannot speak to; report it, do not fail on it.
				r.note("phase %q: %s (the simulation cannot verify this filter's own data)", phase.Name, reason)
			}
			if len(structural) > 0 {
				r.problem(phase.Name, lintProblemWedge, strings.Join(structural, "; "))
				skipped[phase.ID] = "it cannot start behind its source phases"
				continue
			}
		}

		var advancing map[uint]struct{}
		if len(phase.AdvancementFilters) == 0 {
			// A filterless phase is scheduled by hand; assume the
			// whole field plays it rather than wedging everything
			// behind it.
			advancing = make(map[uint]struct{}, len(r.teams))
			for _, t := range r.teams {
				advancing[t.ID] = struct{}{}
			}
		} else {
			var err error
			advancing, _, err = r.m.runAdvancementFilters(r.ctx, phase, r.phases, complete, "", r.teams)
			if err != nil {
				r.problem(phase.Name, lintProblemRuntime, fmt.Sprintf("advancement filters raised an error: %v", err))
				skipped[phase.ID] = "its advancement filters crashed"
				continue
			}
			if len(advancing) == 0 {
				r.problem(phase.Name, lintProblemNoEntrants, "")
				skipped[phase.ID] = "it advanced no teams"
				continue
			}
		}

		// A one-team field is degenerate at any roster above one
		// team: this is the round a suppression boundary lets
		// through with a single entrant.
		if len(advancing) == 1 && r.size >= 2 {
			r.problem(phase.Name, lintProblemDegenerate, "")
		}

		if err := r.completePhase(byID[phase.ID], advancing); err != nil {
			return err
		}
		complete[phase.ID] = true
	}
	return nil
}

// completePhase synthesizes the results a finished phase would leave
// behind: one completed placement and one score per entrant, with
// distinct scores so the downstream board ranks unambiguously, and
// freezes the in-memory phase row the readiness checks read.
func (r *lintSimRunner) completePhase(phase *GamePhase, advancing map[uint]struct{}) error {
	ids := make([]uint, 0, len(advancing))
	for id := range advancing {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })

	n := len(ids)
	for i, id := range ids {
		placement := MatchPlacement{
			Round:   1,
			Match:   i + 1,
			PhaseID: phase.ID,
			TeamID:  id,
			State:   MatchStateComplete,
		}
		if err := r.d.Create(&placement).Error; err != nil {
			return err
		}
		score := MatchScore{
			Score:            (n - i) * 100,
			MatchPlacementID: placement.ID,
			GamePhaseID:      phase.ID,
			TeamID:           id,
		}
		if err := r.d.Create(&score).Error; err != nil {
			return err
		}
	}
	phase.Frozen = true
	return nil
}

// lintSkippedSourceReason reports whether any of the phase's filters
// reads from a phase the simulation already skipped, with the reason
// carried forward so the note explains the chain.
func lintSkippedSourceReason(phase GamePhase, phases []GamePhase, skipped map[uint]string) (string, bool) {
	for _, filter := range phase.AdvancementFilters {
		if filter.SelectFrom == 0 {
			continue
		}
		why, bad := skipped[filter.SelectFrom]
		if !bad {
			continue
		}
		name := fmt.Sprintf("phase %d", filter.SelectFrom)
		for _, p := range phases {
			if p.ID == filter.SelectFrom {
				name = p.Name
				break
			}
		}
		return fmt.Sprintf("its source phase %q was not simulated (%s)", name, why), true
	}
	return "", false
}

// lintPhaseNeedsRoles reports whether a phase advances teams by
// participation role: an include filter naming any role other than
// Standard.  Synthetic teams carry no roles, so such a phase would
// advance nobody for reasons that have nothing to do with the authored
// cutoffs; the simulation skips it and its dependents instead of
// inventing role assignments.  Exclude-mode role filters are
// simulatable: with no roles on any team they exclude nobody, which is
// exactly what the simulation models.
func lintPhaseNeedsRoles(phase GamePhase) bool {
	roleFilter := new(ParticipationRoleAdvancement).Name()
	for _, filter := range phase.AdvancementFilters {
		if filter.Filter != roleFilter || filter.Mode != GamePhaseAdvancementFilterModeInclude {
			continue
		}
		for _, part := range strings.Split(filter.Rule, ",") {
			role, ok := team.ParseParticipationRole(strings.TrimSpace(part))
			if !ok || role == "" {
				continue
			}
			return true
		}
	}
	return false
}

// lintSubstituteReadinessFilters temporarily replaces every registered
// filter that carries its own data dependency (anything implementing
// AdvancementFilterReadiness, e.g. BESTNotebook) with a structural
// stand-in, and returns the restore function plus the substituted
// names in sorted order.  The synthetic database holds none of those
// filters' data: the real filter would report itself not-ready or
// select nobody at every size, hiding the size-boundary defects the
// simulation exists to find.
func lintSubstituteReadinessFilters() (func(), []string) {
	originals := map[string]AdvancementFilter{}
	var names []string
	for name, f := range filters {
		if _, ok := f.(AdvancementFilterReadiness); !ok {
			continue
		}
		originals[name] = f
		filters[name] = &lintStructuralFilter{name: name}
		names = append(names, name)
	}
	sort.Strings(names)
	return func() {
		for name, f := range originals {
			filters[name] = f
		}
	}, names
}

// lintStructuralFilter is the simulation's stand-in for a
// data-dependent filter: it selects the filter's own SliceExpr count
// of teams from the field the real filter would see — scoreboard order
// for a scoreboard-fed filter, team number for a roster-fed one — and
// in exclude mode it removes nobody, since which teams the real filter
// would exclude is exactly the data the simulation does not have.
type lintStructuralFilter struct {
	name string
}

func (f *lintStructuralFilter) Name() string { return f.name }

func (f *lintStructuralFilter) Apply(sctx *AdvancementFilterContext, rule string, mode GamePhaseAdvancementFilterMode, sExpr string) error {
	if mode == GamePhaseAdvancementFilterModeExclude {
		return nil
	}
	count, err := f.sliceCount(sExpr, sctx)
	if err != nil {
		return err
	}
	if len(sctx.Scoreboard) > 0 {
		for i := 0; i < count && i < len(sctx.Scoreboard); i++ {
			sctx.Candidates[sctx.Scoreboard[i].Team.ID] = sctx.Scoreboard[i].Team
		}
		return nil
	}
	pool := lintPoolByNumber(sctx)
	for i := 0; i < count && i < len(pool); i++ {
		sctx.Candidates[pool[i].ID] = pool[i]
	}
	return nil
}

func (f *lintStructuralFilter) sliceCount(sExpr string, sctx *AdvancementFilterContext) (int, error) {
	if sExpr == "" {
		return 0, fmt.Errorf("structural simulation of filter %q requires a SliceExpr", f.name)
	}
	e, err := expr.Compile(sExpr)
	if err != nil {
		return 0, err
	}
	out, err := expr.Run(e, sctx)
	if err != nil {
		return 0, err
	}
	count, ok := out.(int)
	if !ok {
		return 0, fmt.Errorf("slicing expression %q yielded %T, want int", sExpr, out)
	}
	return count, nil
}

func lintPoolByNumber(sctx *AdvancementFilterContext) []team.Team {
	pool := make([]team.Team, 0, len(sctx.Pool()))
	for _, t := range sctx.Pool() {
		pool = append(pool, t)
	}
	sort.Slice(pool, func(i, j int) bool { return pool[i].Number < pool[j].Number })
	return pool
}
