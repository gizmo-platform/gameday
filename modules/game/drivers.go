package game

import (
	"context"
	"log/slog"
	"sort"

	"gorm.io/gorm"

	"github.com/gizmo-platform/gameday/modules"
)

// Driver rotation: BEST teams bring a roster of N drivers who take
// turns at the controls in roster order, and the rotation carries on
// from one phase to the next.  The rosters live in whichever module
// registers a modules.DriverRoster (BEST); this file only works out
// who is up.
//
// The rotation is positional.  A team's competitive placements are
// numbered 0, 1, 2, ... across every non-Exhibition phase in
// phaseSequence order, in match order within a phase: the rotation
// index.  The k-th placement (0-based) of phase P has rotation index
// offset + k, where offset is the number of the team's placements in
// the phases before P.  The driver for rotation index j is
// modules.DriverAt: j mod N over the roster while its size has never
// changed, and otherwise taken from the rotation anchors the roster
// editor records at each change (see modules.RotationAnchor), so a
// mid-phase change neither rewrites past matches nor skips the driver
// who was due.  Every scheduled placement
// uses up a turn whatever its result (a no-show or disqualification
// still counts), so a printed sheet never goes stale because of a
// result.
//
// Exhibition phases are practice and run a rotation of their own: each
// starts every team at its first active driver and walks the current
// active roster in number order (k mod N), ignoring the anchors, which
// are indexed in competitive placements.  Nothing an Exhibition phase
// does is counted anywhere else, so the competitive rotation starts
// at the same driver whether or not a practice round was played.

// driverAssigner answers "which driver is up" for one phase.
type driverAssigner struct {
	rosters map[uint][]modules.Driver
	anchors map[uint][]modules.RotationAnchor
	offsets map[uint]int
}

// count is the size of a team's roster (0 when it has none).
func (a *driverAssigner) count(teamID uint) int {
	if a == nil {
		return 0
	}
	return len(a.rosters[teamID])
}

// driver is the driver up for a team's k-th placement in the phase, or
// nil when the team has no roster.
func (a *driverAssigner) driver(teamID uint, k int) *modules.Driver {
	if a == nil {
		return nil
	}
	if k < 0 || len(a.rosters[teamID]) == 0 {
		return nil
	}
	return modules.DriverAt(a.offsets[teamID]+k, a.rosters[teamID], a.anchors[teamID])
}

// driverAssignerFor builds the assigner for a phase.  It is nil when
// no module provides rosters, no team has one, or anything fails along
// the way (logged): a schedule must never fail to print because of
// drivers.  An Exhibition phase gets its own rotation (see the top of
// this file): no offsets and no anchors.
func (m *Module) driverAssignerFor(ctx context.Context, phase GamePhase) *driverAssigner {
	provider, ok := modules.GetDriverRoster()
	if !ok {
		return nil
	}
	rosters, err := provider.TeamDrivers(ctx)
	if err != nil {
		slog.Warn("Error loading driver rosters", "error", err)
		return nil
	}
	if len(rosters) == 0 {
		return nil
	}
	if phase.Role == RoleExhibition {
		return &driverAssigner{rosters: rosters, offsets: map[uint]int{}}
	}
	anchors, err := provider.RotationAnchors(ctx)
	if err != nil {
		slog.Warn("Error loading driver rotation anchors", "error", err)
		return nil
	}
	offsets, err := m.driverOffsets(ctx, phase)
	if err != nil {
		slog.Warn("Error computing driver rotation offsets", "error", err, "phase", phase.ID)
		return nil
	}
	return &driverAssigner{rosters: rosters, anchors: anchors, offsets: offsets}
}

// driverOffsets counts each team's placements in the phases that come
// before phase in phaseSequence, Exhibition phases excluded.  The
// candidate phase is never counted: it has no GamePhase row, so it is
// never in the sequence.
func (m *Module) driverOffsets(ctx context.Context, phase GamePhase) (map[uint]int, error) {
	phases, err := gorm.G[GamePhase](m.db.DB).Find(ctx)
	if err != nil {
		return nil, err
	}
	seq, err := m.phaseSequence(ctx, phases)
	if err != nil {
		return nil, err
	}

	var earlier []uint
	found := false
	for _, p := range seq {
		if p.ID == phase.ID {
			found = true
			break
		}
		if p.Role != RoleExhibition {
			earlier = append(earlier, p.ID)
		}
	}
	if !found {
		// Not a phase this game knows about; nothing comes before it.
		earlier = nil
	}

	offsets := make(map[uint]int)
	if len(earlier) == 0 {
		return offsets, nil
	}
	var rows []struct {
		TeamID uint
		N      int
	}
	if err := m.db.DB.WithContext(ctx).
		Model(&MatchPlacement{}).
		Select("team_id, COUNT(*) AS n").
		Where("phase_id IN ?", earlier).
		Group("team_id").
		Scan(&rows).Error; err != nil {
		return nil, err
	}
	for _, r := range rows {
		offsets[r.TeamID] = r.N
	}
	return offsets, nil
}

// teamPlacementsBefore counts, for the given teams, their placements
// in a phase whose match number is below match: the k of each team's
// placement in that match.
func (m *Module) teamPlacementsBefore(ctx context.Context, phaseID uint, match int, teamIDs []uint) (map[uint]int, error) {
	out := make(map[uint]int, len(teamIDs))
	if len(teamIDs) == 0 {
		return out, nil
	}
	var rows []struct {
		TeamID uint
		N      int
	}
	if err := m.db.DB.WithContext(ctx).
		Model(&MatchPlacement{}).
		Select("team_id, COUNT(*) AS n").
		Where("phase_id = ? AND match < ? AND team_id IN ?", phaseID, match, teamIDs).
		Group("team_id").
		Scan(&rows).Error; err != nil {
		return nil, err
	}
	for _, r := range rows {
		out[r.TeamID] = r.N
	}
	return out, nil
}

// RotationSlot is one of a team's competitive placements in rotation
// order: Index is its rotation index (see the top of this file).
// Started is true once the match is under way or done (anything but
// Scheduled or Queued), which is what "now" is measured against.
type RotationSlot struct {
	Index     int
	PhaseID   uint
	PhaseName string
	Match     int
	State     MatchState
	Started   bool
}

// TeamRotationSlots lists a team's competitive placements in rotation
// order: phases in phaseSequence order with Exhibition phases left out
// (the candidate phase has no GamePhase row, so it never appears), and
// match order within a phase.  It is the same numbering driverOffsets
// and the assigner use, so an index taken from here lands on the match
// the operator picked.
func (m *Module) TeamRotationSlots(ctx context.Context, teamID uint) ([]RotationSlot, error) {
	phases, err := gorm.G[GamePhase](m.db.DB).Find(ctx)
	if err != nil {
		return nil, err
	}
	seq, err := m.phaseSequence(ctx, phases)
	if err != nil {
		return nil, err
	}
	pos := make(map[uint]int, len(seq))
	names := make(map[uint]string, len(seq))
	ids := make([]uint, 0, len(seq))
	for _, p := range seq {
		if p.Role == RoleExhibition {
			continue
		}
		pos[p.ID] = len(ids)
		names[p.ID] = p.Name
		ids = append(ids, p.ID)
	}
	if len(ids) == 0 {
		return nil, nil
	}
	placements, err := gorm.G[MatchPlacement](m.db.DB).
		Where("team_id = ? AND phase_id IN ?", teamID, ids).
		Find(ctx)
	if err != nil {
		return nil, err
	}
	sort.SliceStable(placements, func(i, j int) bool {
		a, b := placements[i], placements[j]
		if pos[a.PhaseID] != pos[b.PhaseID] {
			return pos[a.PhaseID] < pos[b.PhaseID]
		}
		return a.Match < b.Match
	})
	out := make([]RotationSlot, 0, len(placements))
	for i, p := range placements {
		out = append(out, RotationSlot{
			Index:     i,
			PhaseID:   p.PhaseID,
			PhaseName: names[p.PhaseID],
			Match:     p.Match,
			State:     p.State,
			Started:   p.State != MatchStateScheduled && p.State != MatchStateQueued,
		})
	}
	return out, nil
}

// RotationNow is the rotation index a roster change made "now" takes
// effect from: the team's first match that has not started yet, or
// just past its last scheduled match when every one has (the change
// then applies from the first match of a phase not yet scheduled).
func RotationNow(slots []RotationSlot) int {
	for _, s := range slots {
		if !s.Started {
			return s.Index
		}
	}
	return len(slots)
}
