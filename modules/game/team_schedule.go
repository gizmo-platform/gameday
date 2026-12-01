package game

import (
	"log/slog"
	"net/http"
	"path"
	"sort"
	"strconv"
	"strings"

	"github.com/flosch/pongo2/v6"
	"github.com/go-chi/chi/v5"
	"gorm.io/gorm"

	"github.com/gizmo-platform/gameday/modules"
	"github.com/gizmo-platform/gameday/modules/team"
)

// teamScheduleRow is one match of a team's personal schedule: when and
// where the team plays, and who else shares the field with it, listed
// in field/position order.
type teamScheduleRow struct {
	Round     int // one-based, like scheduleRow
	Match     int
	FieldName string
	Position  string
	Others    []string

	// Driver is the roster driver up for this match, nil when the
	// team has no driver roster (see drivers.go).
	Driver *modules.Driver
}

// teamScheduleBlock is one team's complete schedule: every match the
// team is actually placed in, in match order.  A block is the printed
// sheet in views/game/schedule_teams.p2.
type teamScheduleBlock struct {
	Team team.Team
	Rows []teamScheduleRow

	// Drivers is the size of the team's driver roster and FirstDriver
	// the roster number up for the team's first match of the phase;
	// both are 0 when the team has no roster.
	Drivers     int
	FirstDriver int
}

// buildTeamSchedules groups slots into one block per team: blocks
// sorted by team number, rows by match.  A team only gets a block if
// it has at least one slot, and a match only appears in a team's block
// if that team is placed in it; the other teams on the same field in
// that match travel along as the "playing with" column.  A match
// number covers every field at once, so teams on other fields are
// playing a different match and are left off.
func buildTeamSchedules(slots []scheduleSlot) []teamScheduleBlock {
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

	// Walk the slots match group by match group: matches arrive in
	// order, so every team's rows come out in match order too.
	blocks := make(map[uint]*teamScheduleBlock)
	order := []uint{}
	for start := 0; start < len(sorted); {
		end := start
		for end < len(sorted) && sorted[end].Match == sorted[start].Match {
			end++
		}
		group := sorted[start:end]
		for _, s := range group {
			block := blocks[s.Team.ID]
			if block == nil {
				block = &teamScheduleBlock{Team: s.Team}
				blocks[s.Team.ID] = block
				order = append(order, s.Team.ID)
			}
			row := teamScheduleRow{
				Round:     s.Round + 1,
				Match:     s.Match,
				FieldName: s.FieldName,
				Position:  s.PositionName,
			}
			for _, o := range group {
				if o.Team.ID != s.Team.ID && o.FieldID == s.FieldID {
					row.Others = append(row.Others, o.Team.Name)
				}
			}
			block.Rows = append(block.Rows, row)
		}
		start = end
	}

	out := make([]teamScheduleBlock, 0, len(order))
	for _, id := range order {
		out = append(out, *blocks[id])
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Team.Number < out[j].Team.Number })
	return out
}

// applyDrivers fills in which driver is up for each row.  A block's
// rows are already in match order, so a row's index is the k of the
// rotation (see drivers.go).  It reports whether any team has a
// roster, which is what puts the Driver column on the page.
func applyDrivers(blocks []teamScheduleBlock, a *driverAssigner) bool {
	found := false
	for i := range blocks {
		b := &blocks[i]
		b.Drivers = a.count(b.Team.ID)
		if b.Drivers == 0 {
			continue
		}
		found = true
		for k := range b.Rows {
			b.Rows[k].Driver = a.driver(b.Team.ID, k)
		}
		if len(b.Rows) > 0 && b.Rows[0].Driver != nil {
			b.FirstDriver = b.Rows[0].Driver.Number
		}
	}
	return found
}

// uiViewPhaseTeamSchedules renders one compact schedule block per team
// for a phase, each block starting a fresh printed page so a single
// print job produces one sheet per team.  Teams come from the phase's
// placements, so only teams that actually have matches get a sheet,
// and completed matches are never filtered: unlike the grid view, a
// printed handout is a complete reference.  ?team=<number> (repeatable)
// narrows the page to specific teams for reprinting.
func (m *Module) uiViewPhaseTeamSchedules(w http.ResponseWriter, r *http.Request) {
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
	blocks := buildTeamSchedules(slots)
	drivers := applyDrivers(blocks, m.driverAssignerFor(r.Context(), phase))

	noTeamMatch := false
	if nums := r.URL.Query()["team"]; len(nums) > 0 {
		want := make(map[int]bool, len(nums))
		for _, n := range nums {
			if v, err := strconv.Atoi(strings.TrimSpace(n)); err == nil {
				want[v] = true
			}
		}
		kept := make([]teamScheduleBlock, 0, len(blocks))
		for _, b := range blocks {
			if want[b.Team.Number] {
				kept = append(kept, b)
			}
		}
		blocks = kept
		noTeamMatch = len(blocks) == 0
	}

	m.ws.DoTemplate(w, r, "views/game/schedule_teams.p2", pongo2.Context{
		"phase":       phase,
		"blocks":      blocks,
		"noTeamMatch": noTeamMatch,
		"drivers":     drivers,
		"backPhases":  path.Join(m.basePath, "schedule"),
	})
}
