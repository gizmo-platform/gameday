package game

import (
	"context"
	"encoding/csv"
	"fmt"
	"log/slog"
	"net/http"
	"path"
	"sort"
	"strconv"
	"strings"

	"github.com/flosch/pongo2/v6"
	"github.com/go-chi/chi/v5"
	"gorm.io/gorm"

	"github.com/gizmo-platform/gameday/modules/team"
	"github.com/gizmo-platform/gameday/pkg/schedgen"
)

func (m *Module) uiViewPhaseList(w http.ResponseWriter, r *http.Request) {
	phases, err := gorm.G[GamePhase](m.db.DB).Find(r.Context())
	if err != nil {
		slog.Error("Error retreiving field positions", "error", err)
		m.ws.DoTemplate(w, r, "errors/internal.p2", pongo2.Context{"error": err})
		return
	}

	scheduleAvailable := make(map[uint]bool)
	for _, phase := range phases {
		tmp, err := gorm.G[MatchPlacement](m.db.DB).
			Where("phase_id = ?", phase.ID).
			Find(r.Context())
		scheduleAvailable[phase.ID] = (len(tmp) > 0) && (err == nil)
	}

	phaseComplete, err := m.phaseCompletionStates(r.Context(), phases)
	if err != nil {
		slog.Error("Error determining phase completion", "error", err)
		m.ws.DoTemplate(w, r, "errors/internal.p2", pongo2.Context{"error": err})
		return
	}

	teams, err := m.tm.ListTeams(r.Context(), team.Team{})
	if err != nil {
		slog.Error("Error loading team roster", "error", err)
		m.ws.DoTemplate(w, r, "errors/internal.p2", pongo2.Context{"error": err})
		return
	}

	// This has to be a second pass to ensure that all the phasing
	// information is populated.  This could be pushed down into
	// the database by a more skilled programmer.
	canSchedule := make(map[uint]bool)
	cannotScheduleMsg := make(map[uint]string)
	for _, phase := range phases {
		verdict, err := m.phaseSchedulable(r.Context(), phase, phases, phaseComplete, teams)
		if err != nil {
			slog.Debug("Could not load advancement filters for phase", "phase", phase.ID, "error", err)
			m.ws.DoTemplate(w, r, "errors/internal.p2", pongo2.Context{"error": err})
			return
		}
		canSchedule[phase.ID] = verdict.CanRun
		if !verdict.CanRun {
			// Joined in Go: pongo2 only autoescapes string-kinded
			// values, so the reasons travel as one flat string.
			cannotScheduleMsg[phase.ID] = strings.Join(verdict.Reasons, "; ")
		}
	}

	whenActive, whenMsg, err := m.whenStates(r.Context(), phases, phaseComplete, teams)
	if err != nil {
		slog.Error("Error evaluating phase When conditions", "error", err)
		m.ws.DoTemplate(w, r, "errors/internal.p2", pongo2.Context{"error": err})
		return
	}

	// Only the next phase up gets a Generate Schedule control: a phase
	// still waiting behind an unfrozen source has nothing to explain,
	// because the source is itself the next thing to do.  Suppressed
	// phases are skipped too: they can never receive a control (the
	// template withholds it), so stopping at one would strand every
	// phase behind it with no button at all.
	nextPhase := make(map[uint]bool)
	sequence, err := m.phaseSequence(r.Context(), phases)
	if err != nil {
		slog.Error("Error ordering phases", "error", err)
		m.ws.DoTemplate(w, r, "errors/internal.p2", pongo2.Context{"error": err})
		return
	}
	next := nextPhaseUp(sequence, scheduleAvailable, whenActive)
	if next != 0 {
		nextPhase[next] = true
	}

	hasCandidate, err := m.candidateExists(r.Context())
	if err != nil {
		slog.Error("Error checking for a candidate schedule", "error", err)
		m.ws.DoTemplate(w, r, "errors/internal.p2", pongo2.Context{"error": err})
		return
	}

	ctx := pongo2.Context{
		"phases":            phases,
		"completed":         phaseComplete,
		"schedule":          scheduleAvailable,
		"canSchedule":       canSchedule,
		"cannotScheduleMsg": cannotScheduleMsg,
		"nextPhase":         nextPhase,
		"hasCandidate":      hasCandidate,
		"whenActive":        whenActive,
		"whenMsg":           whenMsg,
	}

	m.ws.DoTemplate(w, r, "views/game/phases.p2", ctx)
}

// scheduleGate enforces that a phase's advancement filters can run
// before allowing a schedule action, closing the vector of hitting the
// select, preview, or accept endpoints directly while the generation
// parameters are unmet.  The override parameter lets an operator
// through to the manual team picker when the automatic selection cannot
// run; it travels with the operator through the preview and accept
// posts, so it is read from the form as well as the query string.  It
// renders the blocked page and reports true when the request should be
// aborted; false when the action may proceed.
func (m *Module) scheduleGate(w http.ResponseWriter, r *http.Request, phase GamePhase, teams []team.Team) bool {
	if r.FormValue("override") != "" {
		return false
	}

	phases, err := gorm.G[GamePhase](m.db.DB).Find(r.Context())
	if err != nil {
		slog.Error("Error loading phases for schedule gate", "error", err)
		m.ws.DoTemplate(w, r, "errors/internal.p2", pongo2.Context{"error": err})
		return true
	}
	phaseComplete, err := m.phaseCompletionStates(r.Context(), phases)
	if err != nil {
		slog.Error("Error determining phase completion for schedule gate", "error", err)
		m.ws.DoTemplate(w, r, "errors/internal.p2", pongo2.Context{"error": err})
		return true
	}
	verdict, err := m.phaseSchedulable(r.Context(), phase, phases, phaseComplete, teams)
	if err != nil {
		slog.Error("Error evaluating advancement readiness", "phase", phase.ID, "error", err)
		m.ws.DoTemplate(w, r, "errors/internal.p2", pongo2.Context{"error": err})
		return true
	}
	if verdict.CanRun {
		return false
	}

	slog.Info("Generation parameters unmet, blocking schedule action",
		"phase", phase.ID,
		"reasons", verdict.Reasons,
	)
	m.ws.DoTemplate(w, r, "views/game/schedule_blocked.p2", pongo2.Context{
		"phase":   phase,
		"reasons": verdict.Reasons,
		// The gate fires on select-teams, preview, and accept alike,
		// so the escape hatch always returns to the start of the
		// flow: the team picker, with the manual selection unlocked.
		"backPhases": path.Join(m.basePath, "schedule"),
		"overrideLink": fmt.Sprintf("%s?st=%s&override=1",
			path.Join(m.basePath, "schedule", "phases", strconv.Itoa(int(phase.ID)), "select-teams"),
			phase.ScheduleType,
		),
	})
	return true
}

// scheduleRow is one match row of the schedule template
// (views/game/schedule.p2).  Placements is keyed "<fieldID>-<positionID>".
type scheduleRow struct {
	Round      int
	Match      int
	Placements map[string]team.Team
	Completed  bool

	// Drivers holds the driver number (DN) up in each placement, keyed
	// like Placements; absent when unknown.  Labels, when non-nil, is
	// each cell's composed text (see schedule_show.go); nil means the
	// cell shows the team name.
	Drivers map[string]int
	Labels  map[string]string
}

// scheduleSlot is one team's slot in a match, the input to
// buildScheduleRows.  Both the onsite schedule (MatchPlacement) and the
// cloud schedule (CloudMatchPlacement) map their rows to slots so they
// render identically.  FieldName and PositionName carry the display
// names for outputs that list slots linearly (the team schedule
// sheets); the grid view derives names from the field/position columns
// instead, so those callers leave them empty.
type scheduleSlot struct {
	Round        int
	Match        int
	FieldID      uint
	PositionID   uint
	FieldName    string
	PositionName string
	Team         team.Team
	State        MatchState

	// DN is the roster number of the driver up in this slot, 0 when
	// unknown or not asked for (see assignSlotDrivers).
	DN int
}

// phaseScheduleSlots loads a phase's match placements as schedule
// slots, with team, field, and position data preloaded so both the
// grid view and the team schedule sheets can be built from one query.
func (m *Module) phaseScheduleSlots(ctx context.Context, phaseID uint) ([]scheduleSlot, error) {
	placements, err := gorm.G[MatchPlacement](m.db.DB).
		Preload("Team.Division", nil).
		Preload("Field", nil).
		Preload("Position", nil).
		Where(&MatchPlacement{PhaseID: phaseID}).
		Find(ctx)
	if err != nil {
		return nil, err
	}
	slots := make([]scheduleSlot, 0, len(placements))
	for _, p := range placements {
		slots = append(slots, scheduleSlot{
			Round:        p.Round,
			Match:        p.Match,
			FieldID:      p.FieldID,
			PositionID:   p.PositionID,
			FieldName:    p.Field.Name,
			PositionName: p.Position.Name,
			Team:         p.Team,
			State:        p.State,
		})
	}
	return slots, nil
}

// buildScheduleRows groups slots into one row per match, in match
// order.  Rounds are stored zero-based and displayed one-based.  A
// match is Completed when every one of its slots is in a terminal
// state (complete, no show, or disqualified).
func buildScheduleRows(slots []scheduleSlot) []scheduleRow {
	sorted := make([]scheduleSlot, len(slots))
	copy(sorted, slots)
	sort.SliceStable(sorted, func(i, j int) bool {
		a, b := sorted[i], sorted[j]
		if a.Match != b.Match {
			return a.Match < b.Match
		}
		if a.FieldID != b.FieldID {
			return a.FieldID < b.FieldID
		}
		return a.PositionID < b.PositionID
	})

	rows := []scheduleRow{}
	for _, s := range sorted {
		if n := len(rows); n == 0 || rows[n-1].Match != s.Match {
			rows = append(rows, scheduleRow{
				Round:      s.Round + 1,
				Match:      s.Match,
				Placements: make(map[string]team.Team),
				Completed:  true,
			})
		}
		row := &rows[len(rows)-1]
		key := fmt.Sprintf("%d-%d", s.FieldID, s.PositionID)
		row.Placements[key] = s.Team
		if s.DN > 0 {
			if row.Drivers == nil {
				row.Drivers = make(map[string]int)
			}
			row.Drivers[key] = s.DN
		}
		if s.State != MatchStateComplete && s.State != MatchStateNoShow && s.State != MatchStateDisqualified {
			row.Completed = false
		}
	}
	return rows
}

// nextPhaseUp picks the one phase that is next to be scheduled: the
// first in dependency order that has no schedule, is not frozen, and is
// not suppressed. Suppressed phases are skipped rather than stopped at:
// they can never be generated, so stopping at one would strand every
// phase behind it. Zero means no phase is waiting.
func nextPhaseUp(sequence []GamePhase, scheduled, whenActive map[uint]bool) uint {
	for _, phase := range sequence {
		if scheduled[phase.ID] || phase.Frozen || !whenActive[phase.ID] {
			continue
		}
		return phase.ID
	}
	return 0
}

// candidateExists reports whether a previewed but not yet accepted
// schedule is stored under CandidatePhase.
func (m *Module) candidateExists(ctx context.Context) (bool, error) {
	n, err := gorm.G[MatchPlacement](m.db.DB).
		Where("phase_id = ?", CandidatePhase).
		Count(ctx, "id")
	return n > 0, err
}

// showsProposal reports whether a phase's schedule page should show the
// stored candidate as its proposed schedule: a candidate exists, the
// phase has no schedule of its own, and it is the phase next up to be
// scheduled (the one the phase list offers Generate Schedule for). The
// candidate carries no record of which phase it was generated for, and
// the next-up phase is the only one a preview could have been for
// without the operator overriding the sequence.
func (m *Module) showsProposal(ctx context.Context, phaseID uint) (bool, error) {
	if ok, err := m.candidateExists(ctx); err != nil || !ok {
		return false, err
	}

	phases, err := gorm.G[GamePhase](m.db.DB).Find(ctx)
	if err != nil {
		return false, err
	}
	var withPlacements []uint
	if err := m.db.DB.Model(&MatchPlacement{}).Distinct("phase_id").Pluck("phase_id", &withPlacements).Error; err != nil {
		return false, err
	}
	scheduled := make(map[uint]bool, len(withPlacements))
	for _, id := range withPlacements {
		scheduled[id] = true
	}
	if scheduled[phaseID] {
		return false, nil
	}

	phaseComplete, err := m.phaseCompletionStates(ctx, phases)
	if err != nil {
		return false, err
	}
	teams, err := m.tm.ListTeams(ctx, team.Team{})
	if err != nil {
		return false, err
	}
	whenActive, _, err := m.whenStates(ctx, phases, phaseComplete, teams)
	if err != nil {
		return false, err
	}
	sequence, err := m.phaseSequence(ctx, phases)
	if err != nil {
		return false, err
	}
	return nextPhaseUp(sequence, scheduled, whenActive) == phaseID, nil
}

func (m *Module) uiViewPhaseSchedule(w http.ResponseWriter, r *http.Request) {
	gPhase := m.ws.StrToUint(chi.URLParam(r, "id"))

	phase, err := gorm.G[GamePhase](m.db.DB).
		Where(&GamePhase{ID: gPhase}).
		First(r.Context())
	if err != nil {
		slog.Error("Error retreiving phase", "error", err)
		m.ws.DoTemplate(w, r, "errors/internal.p2", pongo2.Context{"error": err})
		return
	}

	slots, err := m.phaseScheduleSlots(r.Context(), gPhase)
	if err != nil {
		slog.Error("Error retreiving match placements", "error", err)
		m.ws.DoTemplate(w, r, "errors/internal.p2", pongo2.Context{"error": err})
		return
	}

	// A phase with no schedule of its own that is next up to be
	// scheduled shows the stored candidate, marked as proposed, so the
	// operator can review a preview again after leaving its page.
	source := gPhase
	proposed := false
	if len(slots) == 0 {
		proposed, err = m.showsProposal(r.Context(), gPhase)
		if err != nil {
			slog.Error("Error checking for a proposed schedule", "phase", gPhase, "error", err)
			m.ws.DoTemplate(w, r, "errors/internal.p2", pongo2.Context{"error": err})
			return
		}
		if proposed {
			source = CandidatePhase
			slots, err = m.phaseScheduleSlots(r.Context(), CandidatePhase)
			if err != nil {
				slog.Error("Error retreiving candidate placements", "error", err)
				m.ws.DoTemplate(w, r, "errors/internal.p2", pongo2.Context{"error": err})
				return
			}
		}
	}
	// The cell contents are composable (?show=, schedule_show.go).
	// Driver numbers are worked out over the whole phase before the
	// completed-match filter below, so a DN never shifts as matches
	// finish.  A proposed schedule rotates as the phase it is for.
	show := parseScheduleShow(r.URL.Query())
	dnUnavailable := false
	if show.DN {
		a := m.driverAssignerFor(r.Context(), phase)
		dnUnavailable = a == nil
		assignSlotDrivers(slots, a)
	}
	schedule := buildScheduleRows(slots)
	applyScheduleShow(schedule, show)

	fields, err := gorm.G[Field](m.db.DB).
		Preload("Divisions", nil).
		Where("id in (select distinct(field_id) from match_placements where phase_id = ?)", source).
		Find(r.Context())
	if err != nil {
		slog.Error("Error loading fields", "error", err)
		m.ws.DoTemplate(w, r, "errors/internal.p2", pongo2.Context{"error": err})
		return
	}
	sort.Slice(fields, func(i, j int) bool {
		return fields[i].ID < fields[j].ID
	})

	positions, err := gorm.G[FieldPosition](m.db.DB).Find(r.Context())
	if err != nil {
		slog.Error("Error loading positions", "error", err)
		m.ws.DoTemplate(w, r, "errors/internal.p2", pongo2.Context{"error": err})
		return
	}

	// Filter completed matches from the schedule display unless ?all
	// is set. Only the active phase is filtered; frozen phases always
	// render their full schedule.
	showAll := strings.ToLower(r.URL.Query().Get("all")) != ""
	if !showAll && phase.Active {
		filtered := []scheduleRow{}
		for _, row := range schedule {
			if !row.Completed {
				filtered = append(filtered, row)
			}
		}
		schedule = filtered
	}

	ctx := pongo2.Context{
		"phase":     phase,
		"fields":    fields,
		"positions": positions,
		"schedule":  schedule,
		"proposed":  proposed,

		"showControls":  true,
		"show":          show,
		"showAll":       showAll,
		"dnUnavailable": dnUnavailable,
	}

	switch r.URL.Query().Get("format") {
	case "csv":
		cw := csv.NewWriter(w)

		for _, row := range schedule {
			cFields := []string{}
			for _, field := range fields {
				for _, position := range positions {
					key := fmt.Sprintf("%d-%d", field.ID, position.ID)
					cell := row.Placements[key].Name
					if row.Labels != nil {
						cell = row.Labels[key]
					}
					cFields = append(cFields, cell)
				}
			}
			slog.Debug("Schedule CSV", "row", cFields)
			if err := cw.Write(cFields); err != nil {
				slog.Error("Error writing CSV", "error", err)
			}
		}
		cw.Flush()

	default:
		m.ws.DoTemplate(w, r, "views/game/schedule.p2", ctx)
	}
}

func (m *Module) uiViewPhaseScoreStats(w http.ResponseWriter, r *http.Request) {
	gPhase := m.ws.StrToUint(chi.URLParam(r, "id"))

	phase, err := gorm.G[GamePhase](m.db.DB).
		Where(&GamePhase{ID: gPhase}).
		First(r.Context())
	if err != nil {
		slog.Error("Error retreiving phase", "error", err)
		m.ws.DoTemplate(w, r, "errors/internal.p2", pongo2.Context{"error": err})
		return
	}

	stats, err := m.PhaseScoreStats(r.Context(), gPhase)
	if err != nil {
		slog.Error("Error computing phase score stats", "error", err)
		m.ws.DoTemplate(w, r, "errors/internal.p2", pongo2.Context{"error": err})
		return
	}

	ctx := pongo2.Context{
		"phase":        phase,
		"stats":        stats,
		"backSchedule": path.Join(m.basePath, "schedule", "phases", fmt.Sprint(gPhase)),
		"backPhases":   path.Join(m.basePath, "schedule"),
	}

	m.ws.DoTemplate(w, r, "views/game/phase_score_stats.p2", ctx)
}

// PhaseRanking is the ranked scoreboard of a single phase for a single
// division: the whole field for a phase that is not division aware
// (Division is then the empty string), or one division of a division
// aware phase.  Ranks restart at 1 in each division.
type PhaseRanking struct {
	PhaseID   uint
	PhaseName string
	Role      PhaseRole
	Division  string
	Rows      []RankingRow
}

// phaseRankingForPhase computes the ranking tables for one phase: a
// single table for a phase that is not division aware, or one table
// per division that has ranked teams for a division aware phase.
func (m *Module) phaseRankingForPhase(ctx context.Context, phase GamePhase) ([]PhaseRanking, error) {
	divisions, err := m.whenDivisions(ctx, phase)
	if err != nil {
		return nil, err
	}

	tables := []PhaseRanking{}
	for _, division := range divisions {
		rows, err := m.scoreboardRankings(ctx, phase.ID, division)
		if err != nil {
			return nil, err
		}
		if phase.DivisionAware && len(rows) == 0 {
			continue
		}
		tables = append(tables, PhaseRanking{
			PhaseID:   phase.ID,
			PhaseName: phase.Name,
			Role:      phase.Role,
			Division:  division,
			Rows:      rows,
		})
	}
	return tables, nil
}

// uiViewPhaseRankings shows the final scoreboard rankings of a frozen
// phase, ranked by the phase's configured score summation and
// tie-breaker, without pagination.  A division aware phase gets one
// table per division that has ranked teams.
func (m *Module) uiViewPhaseRankings(w http.ResponseWriter, r *http.Request) {
	gPhase := m.ws.StrToUint(chi.URLParam(r, "id"))

	phase, err := gorm.G[GamePhase](m.db.DB).
		Where(&GamePhase{ID: gPhase}).
		First(r.Context())
	if err != nil {
		slog.Error("Error retreiving phase", "error", err)
		m.ws.DoTemplate(w, r, "errors/internal.p2", pongo2.Context{"error": err})
		return
	}
	if !phase.Frozen {
		m.ws.DoTemplate(w, r, "errors/internal.p2", pongo2.Context{"error": fmt.Errorf("phase %q is not frozen", phase.Name)})
		return
	}

	tables, err := m.phaseRankingForPhase(r.Context(), phase)
	if err != nil {
		slog.Error("Error computing phase rankings", "error", err)
		m.ws.DoTemplate(w, r, "errors/internal.p2", pongo2.Context{"error": err})
		return
	}

	ctx := pongo2.Context{
		"phase":        phase,
		"tables":       tables,
		"backSchedule": path.Join(m.basePath, "schedule", "phases", fmt.Sprint(gPhase)),
		"backPhases":   path.Join(m.basePath, "schedule"),
	}

	m.ws.DoTemplate(w, r, "views/game/phase_rankings.p2", ctx)
}

func (m *Module) uiViewPhaseMakeActive(w http.ResponseWriter, r *http.Request) {
	gPhase := m.ws.StrToUint(chi.URLParam(r, "id"))

	m.db.Transaction(func(tx *gorm.DB) error {
		_, err := gorm.G[GamePhase](tx).
			Where(&GamePhase{Active: true}).
			Update(r.Context(), "Active", false)
		if err != nil {
			slog.Error("Error deactivating all schedule phases", "error", err)
			m.ws.DoTemplate(w, r, "errors/internal.p2", pongo2.Context{"error": err})
			return err
		}

		_, err = gorm.G[GamePhase](tx).
			Where(&GamePhase{ID: gPhase}).
			Update(r.Context(), "Active", true)
		if err != nil {
			slog.Error("Error activating schedule phase", "error", err)
			m.ws.DoTemplate(w, r, "errors/internal.p2", pongo2.Context{"error": err})
			return err
		}

		return nil
	})
	http.Redirect(w, r, path.Join(m.basePath, "schedule"), http.StatusSeeOther)
}

func (m *Module) uiViewPhaseMakeFrozen(w http.ResponseWriter, r *http.Request) {
	gPhase := m.ws.StrToUint(chi.URLParam(r, "id"))

	_, err := gorm.G[GamePhase](m.db.DB).
		Where(&GamePhase{ID: gPhase}).
		Update(r.Context(), "Frozen", true)
	if err != nil {
		slog.Error("Error freezing schedule phase", "error", err)
		m.ws.DoTemplate(w, r, "errors/internal.p2", pongo2.Context{"error": err})
		return
	}
	http.Redirect(w, r, path.Join(m.basePath, "schedule"), http.StatusSeeOther)
}

func (m *Module) uiViewPhaseToggleScoresVisibility(w http.ResponseWriter, r *http.Request) {
	gPhase := m.ws.StrToUint(chi.URLParam(r, "id"))

	hide := strings.HasSuffix(r.URL.Path, "make-scores-hidden")

	_, err := gorm.G[GamePhase](m.db.DB).
		Where(&GamePhase{ID: gPhase}).
		Update(r.Context(), "HideScores", hide)
	if err != nil {
		slog.Error("Error toggling hide scores", "error", err)
		m.ws.DoTemplate(w, r, "errors/internal.p2", pongo2.Context{"error": err})
		return
	}
	http.Redirect(w, r, path.Join(m.basePath, "schedule"), http.StatusSeeOther)
}

func (m *Module) uiViewPhaseScheduleSelectTeams(w http.ResponseWriter, r *http.Request) {
	gPhase := m.ws.StrToUint(chi.URLParam(r, "id"))
	phase, err := gorm.G[GamePhase](m.db.DB).
		Preload("AdvancementFilters", nil).
		Where(&GamePhase{ID: gPhase}).
		First(r.Context())
	if err != nil {
		slog.Error("Error loading phase for schedule parameter selection", "error", err)
		m.ws.DoTemplate(w, r, "errors/internal.p2", pongo2.Context{"error": err})
		return
	}
	slog.Debug("Selected game phase", "phase", phase)

	teams, err := m.tm.ListTeams(r.Context(), team.Team{})
	if err != nil {
		slog.Error("Error retreiving field positions", "error", err)
		m.ws.DoTemplate(w, r, "errors/internal.p2", pongo2.Context{"error": err})
		return
	}
	blocked, suppression := m.whenGate(w, r, phase, teams)
	if blocked {
		return
	}
	if m.scheduleGate(w, r, phase, teams) {
		return
	}

	fields, err := m.ListFields(r.Context(), Field{})
	if err != nil {
		slog.Error("Error loading fields", "error", err)
		m.ws.DoTemplate(w, r, "errors/internal.p2", pongo2.Context{"error": err})
		return
	}

	positions, err := gorm.G[FieldPosition](m.db.DB).Find(r.Context())
	if err != nil {
		slog.Error("Error loading positions", "error", err)
		m.ws.DoTemplate(w, r, "errors/internal.p2", pongo2.Context{"error": err})
		return
	}

	scfg, err := schedgen.GetConfig(r.URL.Query().Get("st"))
	if err != nil {
		slog.Error("Error getting scheduler config", "error", err)
		m.ws.DoTemplate(w, r, "errors/internal.p2", pongo2.Context{"error": err})
		return
	}

	// A division whose suppression condition holds plays no matches in
	// this phase, so its teams are not offered for scheduling at all.
	scheduledTeams := teamsExcludingSuppressedDivisions(teams, suppression)

	ctx := pongo2.Context{
		"phase":         phase,
		"teams":         scheduledTeams,
		"manualEnabled": true,
		"fields":        fields,
		"positions":     positions,
		"scheduletype":  r.URL.Query().Get("st"),
		"schedulemax":   scfg.MaxRounds(),
		"scheduledef":   scfg.DefaultRounds(),
		// Match widths the operator can pin; Automatic (0) lets
		// the generator choose based on the team count.
		"widthOptions": widthOptions(len(scheduledTeams), len(fields), len(positions)),
		// The pack layout select only earns its place when packing
		// groups actually exist to lay out.
		"packingAvailable": len(m.divisionPacking(r.Context())) > 0,
	}

	advancingTeams := make(map[uint]struct{})
	if len(phase.AdvancementFilters) > 0 {
		ctx["manualEnabled"] = false

		// A blank division will result in the advancement
		// filters being called with an empty filter, which
		// will select all teams across all divisions.
		divisionNames := []string{""}
		if phase.DivisionAware {
			var divisions []team.Division
			if res := m.db.Raw().Model(&team.Division{}).Find(&divisions); res.Error != nil {
				m.ws.DoTemplate(w, r, "errors/internal.p2", pongo2.Context{"error": res.Error})
				return
			}
			divisionNames = make([]string, len(divisions))
			for i, d := range divisions {
				divisionNames[i] = d.Name
			}
		}

		determinations := []AdvancementDeterminationResult{}
		// Operator-facing notes about filters skipped because
		// the phase they read from is suppressed, so a derived
		// skip is visible and never mistaken for a bug.
		suppressedNotes := []string{}
		// And about the divisions this phase itself does not run
		// for, whose teams are therefore not offered at all.
		suppressedDivisions := []string{}

		// Phases and completion states feed the When context for
		// filter-level When expressions.
		phases, err := gorm.G[GamePhase](m.db.DB).Find(r.Context())
		if err != nil {
			slog.Error("Error loading phases for filter When", "error", err)
			m.ws.DoTemplate(w, r, "errors/internal.p2", pongo2.Context{"error": err})
			return
		}
		phaseComplete, err := m.phaseCompletionStates(r.Context(), phases)
		if err != nil {
			slog.Error("Error determining phase completion for filter When", "error", err)
			m.ws.DoTemplate(w, r, "errors/internal.p2", pongo2.Context{"error": err})
			return
		}

		for _, division := range divisionNames {
			if suppression.suppressed(division) {
				// This division does not play the round, so its teams
				// must not be offered for scheduling; the rest of the
				// field still does, which is why the phase as a whole
				// is not suppressed.
				suppressedDivisions = append(suppressedDivisions, suppression.noteFor(division))
				continue
			}
			adv, dets, err := m.runAdvancementFilters(r.Context(), phase, phases, phaseComplete, division, scheduledTeams)
			if err != nil {
				slog.Error("Error running advancement filters", "phase", phase.ID, "division", division, "error", err)
				m.ws.DoTemplate(w, r, "errors/internal.p2", pongo2.Context{"error": err})
				return
			}
			for id := range adv {
				advancingTeams[id] = struct{}{}
			}
			determinations = append(determinations, dets...)

			suppressed, err := m.suppressedFilterSources(r.Context(), phase, phases, phaseComplete, teams, division)
			if err != nil {
				// Notes are presentation only; the filter run
				// above already measured the same suppression.
				slog.Warn("Error building suppressed-source notes", "phase", phase.ID, "division", division, "error", err)
			}
			srcIDs := make([]uint, 0, len(suppressed))
			for srcID := range suppressed {
				srcIDs = append(srcIDs, srcID)
			}
			sort.Slice(srcIDs, func(i, j int) bool { return srcIDs[i] < srcIDs[j] })
			for _, srcID := range srcIDs {
				name := fmt.Sprintf("Phase %d", srcID)
				for _, p := range phases {
					if p.ID == srcID {
						name = p.Name
						break
					}
				}
				if division != "" {
					suppressedNotes = append(suppressedNotes, fmt.Sprintf("%s is suppressed for %s: %s", name, division, suppressed[srcID]))
				} else {
					suppressedNotes = append(suppressedNotes, fmt.Sprintf("%s is suppressed: %s", name, suppressed[srcID]))
				}
			}
		}
		ctx["advancingTeams"] = advancingTeams
		ctx["advancementReasons"] = determinations
		ctx["suppressedSources"] = suppressedNotes
		ctx["suppressedDivisions"] = suppressedDivisions
	}
	// The override parameter is the operator's escape hatch when the
	// automatic selection cannot run: it unlocks the team picker so a
	// schedule can be built by hand.
	if r.URL.Query().Get("override") != "" {
		ctx["manualEnabled"] = true
	}

	m.ws.DoTemplate(w, r, "views/game/schedule_select_teams.p2", ctx)
}

func (m *Module) uiViewPhaseSchedulePreview(w http.ResponseWriter, r *http.Request) {
	r.ParseForm()

	phaseID := m.ws.StrToUint(chi.URLParam(r, "id"))
	phase, err := gorm.G[GamePhase](m.db.DB).Where(&GamePhase{ID: phaseID}).First(r.Context())
	if err != nil {
		slog.Error("Error loading phase", "error", err)
		m.ws.DoTemplate(w, r, "errors/internal.p2", pongo2.Context{"error": err})
		return
	}

	gateTeams, err := m.tm.ListTeams(r.Context(), team.Team{})
	if err != nil {
		slog.Error("Error loading teams for When gate", "error", err)
		m.ws.DoTemplate(w, r, "errors/internal.p2", pongo2.Context{"error": err})
		return
	}
	blocked, suppression := m.whenGate(w, r, phase, gateTeams)
	if blocked {
		return
	}
	if m.scheduleGate(w, r, phase, gateTeams) {
		return
	}

	fields := []Field{}
	for _, f := range r.Form["fields"] {
		field, err := m.ListFields(r.Context(), Field{ID: m.ws.StrToUint(f)})
		if err != nil {
			continue
		}
		if len(field) > 0 {
			fields = append(fields, field[0])
		}
	}
	sort.Slice(fields, func(i, j int) bool {
		return fields[i].ID < fields[j].ID
	})

	positions, err := gorm.G[FieldPosition](m.db.DB).Find(r.Context())
	if err != nil {
		slog.Error("Error loading positions", "error", err)
		m.ws.DoTemplate(w, r, "errors/internal.p2", pongo2.Context{"error": err})
		return
	}

	teams := []team.Team{}
	for _, t := range r.Form["selected_teams"] {
		team, err := m.tm.ListTeams(r.Context(), team.Team{ID: m.ws.StrToUint(t)})
		if err != nil {
			slog.Error("Error loading team", "error", err)
			continue
		}
		teams = append(teams, team...)
	}
	sort.Slice(teams, func(i, j int) bool {
		return teams[i].ID < teams[j].ID
	})

	// A division whose suppression condition holds does not play this
	// round: leaving its teams in would have the generator schedule
	// matches for a round the division is not in.
	teams = teamsExcludingSuppressedDivisions(teams, suppression)

	// A division-aware schedule is built per division, so a team with
	// no division has nowhere to play; it is left out and named rather
	// than failing validation.
	var noDivision []team.Team
	if phase.DivisionAware {
		teams, noDivision = splitTeamsWithoutDivision(teams)
	}

	c := schedgen.Config{
		Fields:    len(fields),
		Positions: len(positions),
		Teams:     len(teams),
		Rounds:    int(m.ws.StrToUint(r.FormValue("rounds"))),
		// An operator may pin the match width; zero lets the
		// generator choose (and possibly degrade) it.
		ActivePositions: int(m.ws.StrToUint(r.FormValue("active_positions"))),
	}

	var s *schedgen.Schedule
	var packingWarnings []string
	var packing map[uint]team.DivisionPacking
	if phase.DivisionAware {
		packing = m.divisionPacking(r.Context())
		s, packingWarnings, err = generateDivisionSchedule(r, m.db.DB, c, fields, teams, positions, packing)
	} else {
		s, err = schedgen.GenerateSchedule(r.FormValue("schedule_type"), c)
	}
	if err != nil {
		slog.Error("Error generating schedule", "error", err)
		m.ws.DoTemplate(w, r, "errors/internal.p2", pongo2.Context{"error": err})
		return
	}
	packingWarnings = append(packingWarnings, bracketizationWarnings(phase.Role, fields, packing)...)
	if w := noDivisionWarning(noDivision); w != "" {
		packingWarnings = append(packingWarnings, w)
	}
	for _, warning := range packingWarnings {
		slog.Warn("Schedule packing", "warning", warning)
	}
	s.Score()
	if err := s.Validate(); err != nil {
		slog.Error("Error generating schedule", "error", err)
		m.ws.DoTemplate(w, r, "errors/internal.p2", pongo2.Context{"error": err})
		return
	}

	if _, err := gorm.G[MatchPlacement](m.db.DB).Where(&MatchPlacement{PhaseID: CandidatePhase}).Delete(r.Context()); err != nil {
		slog.Error("Error clearing candidate match", "error", err)
	}

	cid := m.selectedContestID(r.Context())

	// Waves are written in play order with the match number the
	// schedule's blocks give them (dense from 1 when ungrouped, a
	// block's reserved break left empty, scattered under a weave) and
	// the round counted within the wave's own block, so a second pack's
	// first round is round 1, not "round 2" of the concatenated walk.
	waves := scheduleWaves(s)
	for _, w := range waves {
		for fNum, field := range fields {
			for pNum, position := range positions {
				tID := w.Wave.Team(fNum, pNum)
				if tID < 0 {
					continue
				}
				t := teams[tID]
				mp := MatchPlacement{
					Round:      w.Round,
					Match:      w.Number,
					PhaseID:    CandidatePhase,
					TeamID:     t.ID,
					FieldID:    field.ID,
					PositionID: position.ID,
					State:      MatchStateScheduled,
					ContestID:  cid,
				}

				if err := gorm.G[MatchPlacement](m.db.DB).Create(r.Context(), &mp); err != nil {
					slog.Error("Error saving match placement", "error", err)
					continue
				}
			}
		}
	}

	ctx := pongo2.Context{
		"schedule":  s,
		"teams":     teams,
		"fields":    fields,
		"positions": positions,
		// The preview lists the same waves the placements were
		// written from, in play order, so the board and the rows
		// agree.
		"previewWaves":    waves,
		"packBlocks":      packBlockSummary(s, fields, divisionNames(teams)),
		"packCost":        packCostLine(s),
		"packLayout":      packLayoutFormValue(s.Config.PackLayout),
		"packingWarnings": packingWarnings,
		// The accept form posts to a relative URL, which drops the
		// query string, so the override has to travel as a form field
		// for it to reach the accept gate.
		"override": r.FormValue("override"),
	}

	m.ws.DoTemplate(w, r, "views/game/schedule_preview.p2", ctx)
}

// generateDivisionSchedule builds the per-division configs for a
// division-aware phase, applying the packing plan, and hands them to the
// interleaving generator. The returned warnings describe the packing plan
// as it was applied; they are the operator's notice that a plan could not
// do what it said, rather than a silently different schedule.
func generateDivisionSchedule(r *http.Request, db *gorm.DB, c schedgen.Config, fields []Field, teams []team.Team, positions []FieldPosition, packing map[uint]team.DivisionPacking) (*schedgen.Schedule, []string, error) {
	_ = db
	_ = positions

	// Where the packing blocks go end to end or weave wave by wave is
	// the operator's call for this generation; the form default keeps
	// the classic layout.
	c.PackLayout = packLayoutFromForm(r.FormValue("pack_layout"))

	divConfigs, warnings := buildDivisionConfigs(fields, teams, packing)

	// Fallback to flat scheduling if no division configs
	if len(divConfigs) == 0 {
		s, err := schedgen.GenerateSchedule(r.FormValue("schedule_type"), c)
		return s, warnings, err
	}

	s, err := schedgen.GenerateDivisionSchedule(r.FormValue("schedule_type"), c, divConfigs)
	return s, warnings, err
}

// widthOptionRow is one selectable match width for the schedule form.
type widthOptionRow struct {
	Value int
	Label string
}

// widthOptions lists the match widths an operator can pin for a
// phase, headed by Automatic, which lets the generator narrow the
// width when the team count does not divide into full waves. When the
// full width is ragged, an explicit full-width choice follows, so the
// operator can keep every physical position and accept a solo-wave
// match rather than degrade. Widths below the physical maximum only
// appear when at least one of them could plausibly fit better than the
// full width.
func widthOptions(teams, fields, positions int) []widthOptionRow {
	rows := []widthOptionRow{{
		Value: 0,
		Label: "Automatic",
	}}
	if positions < 2 || fields < 1 {
		return rows
	}
	// Only offer explicit widths when the full width leaves a
	// ragged last wave, which is the case degradation exists for.
	full := schedgen.TierOf(teams, fields*positions)
	if full == schedgen.TierExact {
		return rows
	}
	rows = append(rows, widthOptionRow{
		Value: positions,
		Label: fmt.Sprintf("All %d positions (always full matches)", positions),
	})
	for _, opt := range schedgen.CandidateWidths(teams, fields, positions) {
		if opt.Positions >= positions {
			continue
		}
		rows = append(rows, widthOptionRow{
			Value: opt.Positions,
			Label: fmt.Sprintf("%d positions per field", opt.Positions),
		})
	}
	return rows
}

func (m *Module) uiViewPhaseScheduleAccept(w http.ResponseWriter, r *http.Request) {
	gPhase := m.ws.StrToUint(chi.URLParam(r, "id"))

	phase, err := gorm.G[GamePhase](m.db.DB).Where(&GamePhase{ID: gPhase}).First(r.Context())
	if err != nil {
		slog.Error("Error loading phase", "error", err)
		m.ws.DoTemplate(w, r, "errors/internal.p2", pongo2.Context{"error": err})
		return
	}
	teams, err := m.tm.ListTeams(r.Context(), team.Team{})
	if err != nil {
		slog.Error("Error loading teams for When gate", "error", err)
		m.ws.DoTemplate(w, r, "errors/internal.p2", pongo2.Context{"error": err})
		return
	}
	if blocked, _ := m.whenGate(w, r, phase, teams); blocked {
		return
	}
	if m.scheduleGate(w, r, phase, teams) {
		return
	}

	m.db.Transaction(func(tx *gorm.DB) error {
		_, err := gorm.G[MatchPlacement](tx).
			Where(&MatchPlacement{PhaseID: CandidatePhase}).
			Update(r.Context(), "PhaseID", gPhase)
		if err != nil {
			slog.Error("Error updating schedule phase", "error", err)
			m.ws.DoTemplate(w, r, "errors/internal.p2", pongo2.Context{"error": err})
			return err
		}

		_, err = gorm.G[GamePhase](tx).
			Where(&GamePhase{Active: true}).
			Update(r.Context(), "Active", false)
		if err != nil {
			slog.Error("Error deactivating all schedule phases", "error", err)
			m.ws.DoTemplate(w, r, "errors/internal.p2", pongo2.Context{"error": err})
			return err
		}

		_, err = gorm.G[GamePhase](tx).
			Where(&GamePhase{ID: gPhase}).
			Update(r.Context(), "Active", true)
		if err != nil {
			slog.Error("Error activating schedule phase", "error", err)
			m.ws.DoTemplate(w, r, "errors/internal.p2", pongo2.Context{"error": err})
			return err
		}

		return nil
	})

	http.Redirect(w, r, path.Join(m.basePath, "schedule"), http.StatusSeeOther)
}
