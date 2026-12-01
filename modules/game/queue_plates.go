package game

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sort"
	"strconv"

	"github.com/flosch/pongo2/v6"
	"github.com/go-chi/chi/v5"
	"gorm.io/gorm"

	"github.com/gizmo-platform/gameday/modules"
	"github.com/gizmo-platform/gameday/modules/team"
)

// Queue plates are the full-screen call-queue graphics: every team that
// should be present for a match some number of matches behind the one
// the clock is working on. They are one kind of plate, so like the
// others they are unlinked, unauthenticated, pure black outside the
// graphic, and poll for updates, which is what makes them refresh
// themselves the moment the active match moves on.
//
// Unlike the field plates, a queue plate covers the whole active phase:
// a match's teams are called to one queue area regardless of the field
// they will play on, so the plate names them all and groups them by
// field.

// queuePlateIndexCount is how many queue offsets the plates index
// offers links for. Deeper offsets are reachable by editing the URL;
// production rarely calls more than three matches ahead.
const queuePlateIndexCount = 3

// queuePlateSegment is one team's slice of the plate: the position
// (whose Color2 fills the name box) and the team occupying it.
type queuePlateSegment struct {
	Position FieldPosition
	Team     team.Team

	// Driver is the roster driver up for this match, nil when the team
	// has no driver roster (see drivers.go).
	Driver *modules.Driver
}

// queuePlateField is one field's row on the plate, keeping the
// schedule's position order within it.
type queuePlateField struct {
	Field    Field
	Segments []queuePlateSegment
}

// queuePlate is a resolved queue plate: the phase it belongs to, the
// match the offset names, and the teams due for it. A zero Match means
// there is nothing to show and the plate page stays fully black.
type queuePlate struct {
	Phase  string
	Label  string
	Offset int
	Round  int
	Match  int
	Fields []queuePlateField
}

// queuePlateLabel is the caption a queue plate carries. The first match
// behind the running one is simply "in queue"; deeper offsets say how
// far back they are, so two queue screens in the pit never look alike.
func queuePlateLabel(offset int) string {
	if offset <= 1 {
		return "IN QUEUE"
	}
	return fmt.Sprintf("IN QUEUE %d BACK", offset)
}

// queuePlateTarget resolves which match a queue plate at the given
// offset names. Offset 1 is the match whose teams should be in the
// queue area now: the match the next clock run will act on, which is
// the queued match while another one is running. Offset 2 is the match
// after that, and so on.
//
// The reference is the clock's own target: the timekeeper's next-match
// pointer when it applies to the active phase, otherwise the lowest
// non-terminal match. Reusing that resolution is what keeps the queue
// honest with the timekeeping page, including its sharper edges: a
// match that has gone Scorable is no longer the clock's concern, so the
// queue steps up as soon as a match ends rather than waiting for the
// scorecard. A missing active phase, a phase with no matches left, or
// an offset that steps past the end of the phase is (0, nil): there is
// nothing to name, which the plate renders as pure black.
func (m *Module) queuePlateTarget(ctx context.Context, offset int) (*GamePhase, int, error) {
	if offset < 1 {
		return nil, 0, nil
	}
	phase, err := m.activePhase(ctx)
	if err != nil || phase == nil {
		return nil, 0, err
	}
	nums, err := m.nonTerminalMatchNumbers(ctx, phase.ID)
	if err != nil {
		return nil, 0, err
	}
	cs, err := m.clockSettings(ctx)
	if err != nil && !errors.Is(err, errClockNotConfigured) {
		return nil, 0, err
	}
	current, _ := computeClockTargets(m.clockNextMatchOverride(ctx, cs, phase.ID), nums)
	if current == 0 {
		return nil, 0, nil
	}

	// Offset 1 is the clock's own target, so the search starts on it
	// rather than behind it: a running match is never in its own queue
	// because starting it already advanced the pointer past it.
	start := sort.SearchInts(nums, current)
	if start+offset > len(nums) {
		return nil, 0, nil
	}
	return phase, nums[start+offset-1], nil
}

// queuePlateFor resolves a queue plate: the match the offset names plus
// the teams due for it, grouped by field and ordered by position.
func (m *Module) queuePlateFor(ctx context.Context, offset int) (*queuePlate, error) {
	phase, match, err := m.queuePlateTarget(ctx, offset)
	if err != nil || phase == nil {
		return nil, err
	}

	placements, err := gorm.G[MatchPlacement](m.db.DB).
		Preload("Team", nil).
		Preload("Field", nil).
		Preload("Position", nil).
		Where("phase_id = ? AND match = ?", phase.ID, match).
		Find(ctx)
	if err != nil {
		return nil, err
	}
	if len(placements) == 0 {
		return nil, nil
	}

	// Fields in ID order so the rows never shuffle between polls, and
	// positions in schedule order within each field.
	sort.SliceStable(placements, func(i, j int) bool {
		if placements[i].FieldID != placements[j].FieldID {
			return placements[i].FieldID < placements[j].FieldID
		}
		return placements[i].PositionID < placements[j].PositionID
	})

	// Who drives: a team's k for this match is how many of its
	// placements in the phase come before it.
	assigner := m.driverAssignerFor(ctx, *phase)
	var before map[uint]int
	if assigner != nil {
		ids := make([]uint, 0, len(placements))
		for _, p := range placements {
			ids = append(ids, p.TeamID)
		}
		if before, err = m.teamPlacementsBefore(ctx, phase.ID, match, ids); err != nil {
			slog.Warn("Error counting placements for driver rotation", "error", err, "phase", phase.ID)
			assigner = nil
		}
	}

	plate := &queuePlate{
		Phase:  phase.Name,
		Label:  queuePlateLabel(offset),
		Offset: offset,
		Round:  placements[0].Round,
		Match:  match,
	}
	rowFor := make(map[uint]int, len(placements))
	for _, p := range placements {
		i, ok := rowFor[p.FieldID]
		if !ok {
			i = len(plate.Fields)
			rowFor[p.FieldID] = i
			plate.Fields = append(plate.Fields, queuePlateField{Field: p.Field})
		}
		plate.Fields[i].Segments = append(plate.Fields[i].Segments, queuePlateSegment{
			Position: p.Position,
			Team:     p.Team,
			Driver:   assigner.driver(p.TeamID, before[p.TeamID]),
		})
	}
	return plate, nil
}

// queuePlateTeamData is the JSON shape of one team on a queue plate.
type queuePlateTeamData struct {
	Number int                   `json:"number"`
	Name   string                `json:"name"`
	Driver *queuePlateDriverData `json:"driver,omitempty"`
}

// queuePlateDriverData is the driver up for a team on a queue plate:
// the roster number and the display name ("Driver #N" when unnamed).
type queuePlateDriverData struct {
	Number int    `json:"number"`
	Name   string `json:"name"`
}

// queuePlateSegmentData is the JSON shape of one queue plate box; color
// is the position's alternate color, unprefixed, matching the other
// plate kinds.
type queuePlateSegmentData struct {
	Position string              `json:"position"`
	Color    string              `json:"color"`
	Team     *queuePlateTeamData `json:"team,omitempty"`
}

// queuePlateFieldData is one field's row in the polling payload.
type queuePlateFieldData struct {
	Field    string                  `json:"field"`
	Segments []queuePlateSegmentData `json:"segments,omitempty"`
}

// queuePlateData is the polling payload for one queue offset. With
// nothing to show the plate is only {"current": false} plus the offset,
// and the page empties the graphic.
type queuePlateData struct {
	Current bool                  `json:"current"`
	Phase   string                `json:"phase,omitempty"`
	Label   string                `json:"label,omitempty"`
	Offset  int                   `json:"offset"`
	Round   int                   `json:"round"`
	Match   int                   `json:"match"`
	Fields  []queuePlateFieldData `json:"fields,omitempty"`
}

// queuePlateOffset parses the offset path parameter. Queue numbering
// starts at 1, so zero and anything that is not a number are rejected
// rather than silently showing the first offset.
func queuePlateOffset(raw string) (int, error) {
	offset, err := strconv.Atoi(raw)
	if err != nil || offset < 1 {
		return 0, fmt.Errorf("queue offset must be 1 or greater")
	}
	return offset, nil
}

// queuePlateDataFrom projects a resolved plate onto its wire shape.
func queuePlateDataFrom(plate *queuePlate) queuePlateData {
	if plate == nil {
		return queuePlateData{}
	}
	data := queuePlateData{
		Current: true,
		Phase:   plate.Phase,
		Label:   plate.Label,
		Offset:  plate.Offset,
		Round:   plate.Round,
		Match:   plate.Match,
		Fields:  make([]queuePlateFieldData, 0, len(plate.Fields)),
	}
	for _, group := range plate.Fields {
		row := queuePlateFieldData{
			Field:    group.Field.Name,
			Segments: make([]queuePlateSegmentData, 0, len(group.Segments)),
		}
		for _, segment := range group.Segments {
			teamData := &queuePlateTeamData{
				Number: segment.Team.Number,
				Name:   segment.Team.Name,
			}
			if segment.Driver != nil {
				teamData.Driver = &queuePlateDriverData{
					Number: segment.Driver.Number,
					Name:   segment.Driver.Name,
				}
			}
			row.Segments = append(row.Segments, queuePlateSegmentData{
				Position: segment.Position.Name,
				Color:    segment.Position.Color2,
				Team:     teamData,
			})
		}
		data.Fields = append(data.Fields, row)
	}
	return data
}

// uiViewQueuePlate renders the queue plate for one offset as a browser
// source. The server paints the current queue so the graphic is correct
// before any JavaScript runs; the page then polls to keep it current.
func (m *Module) uiViewQueuePlate(w http.ResponseWriter, r *http.Request) {
	offset, err := queuePlateOffset(chi.URLParam(r, "offset"))
	if err != nil {
		slog.Error("Error parsing queue plate offset", "error", err, "offset", chi.URLParam(r, "offset"))
		m.ws.DoTemplate(w, r, "errors/internal.p2", pongo2.Context{"error": err})
		return
	}

	plate, err := m.queuePlateFor(r.Context(), offset)
	if err != nil {
		slog.Error("Error resolving queue plate", "error", err, "offset", offset)
		m.ws.DoTemplate(w, r, "errors/internal.p2", pongo2.Context{"error": err})
		return
	}
	if plate == nil {
		plate = &queuePlate{}
	}

	m.ws.DoTemplate(w, r, "views/game/queue_plate.p2", pongo2.Context{
		"plate":     *plate,
		"plateMode": plateMode(r),
	})
}

// uiViewQueuePlateData serves the queue plate page's polling payload.
func (m *Module) uiViewQueuePlateData(w http.ResponseWriter, r *http.Request) {
	offset, err := queuePlateOffset(chi.URLParam(r, "offset"))
	if err != nil {
		jsonWriteError(w, http.StatusBadRequest, "offset must be 1 or greater")
		return
	}

	plate, err := m.queuePlateFor(r.Context(), offset)
	if err != nil {
		slog.Error("Error resolving queue plate", "error", err, "offset", offset)
		jsonWriteError(w, http.StatusInternalServerError, "plate lookup failed")
		return
	}

	data := queuePlateDataFrom(plate)
	if !data.Current {
		data.Offset = offset
	}

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(data); err != nil {
		slog.Error("Error sending queue plate data", "error", err)
	}
}
