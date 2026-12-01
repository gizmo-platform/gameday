package game

import (
	"context"
	"log/slog"

	"gorm.io/gorm"

	"github.com/gizmo-platform/gameday/modules"
)

// Driver rotation: BEST teams bring a roster of N drivers who take
// turns at the controls in roster order, and the rotation carries on
// from one phase to the next.  The rosters live in whichever module
// registers a modules.DriverRoster (BEST); this file only works out
// who is up.
//
// The rotation is purely positional.  A team's k-th placement
// (0-based, in match order) in phase P is driven by roster entry
//
//	(offset + k) mod N
//
// where offset is the number of the team's placements in every phase
// that comes before P in phaseSequence.  Every scheduled placement
// uses up a turn whatever its result (a no-show or disqualification
// still counts), so a printed sheet never goes stale because of a
// result.  Exhibition phases are practice: they neither show drivers
// nor advance the rotation.

// driverIndex is the 0-based roster index for a team's k-th placement
// in a phase, given its roster size and the placements it played
// before the phase; -1 when the team has no roster.
func driverIndex(count, offset, k int) int {
	if count <= 0 || offset < 0 || k < 0 {
		return -1
	}
	return (offset + k) % count
}

// driverAssigner answers "which driver is up" for one phase.
type driverAssigner struct {
	rosters map[uint][]modules.Driver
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
	roster := a.rosters[teamID]
	i := driverIndex(len(roster), a.offsets[teamID], k)
	if i < 0 {
		return nil
	}
	d := roster[i]
	return &d
}

// driverAssignerFor builds the assigner for a phase.  It is nil when
// no module provides rosters, no team has one, the phase is an
// Exhibition phase, or anything fails along the way (logged): a
// schedule must never fail to print because of drivers.
func (m *Module) driverAssignerFor(ctx context.Context, phase GamePhase) *driverAssigner {
	if phase.Role == RoleExhibition {
		return nil
	}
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
	offsets, err := m.driverOffsets(ctx, phase)
	if err != nil {
		slog.Warn("Error computing driver rotation offsets", "error", err, "phase", phase.ID)
		return nil
	}
	return &driverAssigner{rosters: rosters, offsets: offsets}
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
