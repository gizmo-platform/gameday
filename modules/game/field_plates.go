package game

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"sort"

	"github.com/flosch/pongo2/v6"
	"github.com/go-chi/chi/v5"
	"gorm.io/gorm"

	"github.com/gizmo-platform/gameday/modules/team"
)

// Field plates are the video-production lower-thirds for a single
// field: a name bar per team, painted with the position's alternate
// color, over a pure-black page so a luma key knocks out everything
// but the graphic. They are one kind of plate; future plate kinds get
// their own sibling routes, files, and templates under the /plates
// namespace.

// fieldPlateSegment is one position's slice of the plate: the position
// (whose Color2 fills the name background) and the team occupying it
// in the current match.
type fieldPlateSegment struct {
	Position FieldPosition
	Team     team.Team
}

// fieldPlate is one field's resolved plate: the field and its current
// match. Segments empty means there is nothing to show, and the plate
// page stays fully black.
type fieldPlate struct {
	Field    Field
	Round    int
	Match    int
	Segments []fieldPlateSegment
}

// fieldPlateCurrentMatch resolves the field's current match: the
// lowest match number in the active phase with at least one
// non-terminal placement on this field, using the same terminal-state
// rule as buildScheduleRows (MatchState.Scored). A missing active
// phase or a field with no remaining matches is not an error: it
// returns (nil, nil), because under a luma key black is transparent
// and an on-air graphic must never gain stray text.
func (m *Module) fieldPlateCurrentMatch(ctx context.Context, fieldID uint) (*fieldPlate, error) {
	phase, err := gorm.G[GamePhase](m.db.DB).Where("active = true").First(ctx)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}

	placements, err := gorm.G[MatchPlacement](m.db.DB).
		Preload("Team", nil).
		Preload("Position", nil).
		Where("phase_id = ? AND field_id = ?", phase.ID, fieldID).
		Find(ctx)
	if err != nil {
		return nil, err
	}

	// Group by match, lowest first; within a match, by position so the
	// plate's name bars keep the schedule's left-to-right order.
	sort.SliceStable(placements, func(i, j int) bool {
		if placements[i].Match != placements[j].Match {
			return placements[i].Match < placements[j].Match
		}
		return placements[i].PositionID < placements[j].PositionID
	})

	for i := 0; i < len(placements); {
		j := i
		for j < len(placements) && placements[j].Match == placements[i].Match {
			j++
		}
		group := placements[i:j]
		i = j

		current := false
		for _, p := range group {
			if !p.State.Scored() {
				current = true
				break
			}
		}
		if !current {
			continue
		}

		plate := &fieldPlate{
			Round:    group[0].Round,
			Match:    group[0].Match,
			Segments: make([]fieldPlateSegment, 0, len(group)),
		}
		for _, p := range group {
			plate.Segments = append(plate.Segments, fieldPlateSegment{
				Position: p.Position,
				Team:     p.Team,
			})
		}
		return plate, nil
	}
	return nil, nil
}

// fieldPlateTeamData is the JSON shape of one team on a plate.
type fieldPlateTeamData struct {
	Number int    `json:"number"`
	Name   string `json:"name"`
}

// fieldPlateSegmentData is the JSON shape of one plate segment; color
// is the position's alternate color, unprefixed, matching the wire
// convention of the other color surfaces.
type fieldPlateSegmentData struct {
	Position string              `json:"position"`
	Color    string              `json:"color"`
	Team     *fieldPlateTeamData `json:"team,omitempty"`
}

// fieldPlateData is the polling payload for one field's plate. With no
// current match the plate is only {"current": false} plus the field
// name, and the page empties the bar.
type fieldPlateData struct {
	Current  bool                    `json:"current"`
	Field    string                  `json:"field,omitempty"`
	Round    int                     `json:"round"`
	Match    int                     `json:"match"`
	Segments []fieldPlateSegmentData `json:"segments,omitempty"`
}

// jsonWriteError writes a JSON error object with the given status, the
// same shape the guard denials use so the plate page's poller can keep
// its last good render on any non-2xx.
func jsonWriteError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(map[string]string{"error": msg}); err != nil {
		slog.Error("Error writing JSON error", "error", err)
	}
}

// fieldPlateField loads the field for a plate route, treating a
// zero-valued or unknown ID as not found. Where(&Field{ID: 0}) would
// silently drop the condition, so the zero guard is required.
func (m *Module) fieldPlateField(ctx context.Context, fieldID uint) (Field, error) {
	if fieldID == 0 {
		return Field{}, gorm.ErrRecordNotFound
	}
	return gorm.G[Field](m.db.DB).Where(&Field{ID: fieldID}).First(ctx)
}

// uiViewFieldPlate renders one field's lower-third for use as a
// browser source. The server paints the current match so the graphic
// is correct before any JavaScript runs; the template then polls the
// data route to keep it current.
func (m *Module) uiViewFieldPlate(w http.ResponseWriter, r *http.Request) {
	field, err := m.fieldPlateField(r.Context(), m.ws.StrToUint(chi.URLParam(r, "id")))
	if err != nil {
		slog.Error("Error loading plate field", "error", err)
		m.ws.DoTemplate(w, r, "errors/internal.p2", pongo2.Context{"error": err})
		return
	}

	plate, err := m.fieldPlateCurrentMatch(r.Context(), field.ID)
	if err != nil {
		slog.Error("Error resolving field plate", "error", err)
		m.ws.DoTemplate(w, r, "errors/internal.p2", pongo2.Context{"error": err})
		return
	}
	if plate == nil {
		plate = &fieldPlate{}
	}
	plate.Field = field

	m.ws.DoTemplate(w, r, "views/game/field_plate.p2", pongo2.Context{
		"field":     field,
		"plate":     *plate,
		"plateMode": plateMode(r),
	})
}

// uiViewFieldPlateData serves the plate page's polling payload.
func (m *Module) uiViewFieldPlateData(w http.ResponseWriter, r *http.Request) {
	fieldID := m.ws.StrToUint(chi.URLParam(r, "id"))
	field, err := m.fieldPlateField(r.Context(), fieldID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			jsonWriteError(w, http.StatusNotFound, "field not found")
			return
		}
		slog.Error("Error loading plate field", "error", err)
		jsonWriteError(w, http.StatusInternalServerError, "field lookup failed")
		return
	}

	plate, err := m.fieldPlateCurrentMatch(r.Context(), fieldID)
	if err != nil {
		slog.Error("Error resolving field plate", "error", err)
		jsonWriteError(w, http.StatusInternalServerError, "plate lookup failed")
		return
	}

	data := fieldPlateData{Field: field.Name}
	if plate != nil {
		data.Current = true
		data.Round = plate.Round
		data.Match = plate.Match
		data.Segments = make([]fieldPlateSegmentData, 0, len(plate.Segments))
		for _, s := range plate.Segments {
			seg := fieldPlateSegmentData{
				Position: s.Position.Name,
				Color:    s.Position.Color2,
			}
			if s.Team.ID != 0 {
				seg.Team = &fieldPlateTeamData{Number: s.Team.Number, Name: s.Team.Name}
			}
			data.Segments = append(data.Segments, seg)
		}
	}

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(data); err != nil {
		slog.Error("Error sending field plate data", "error", err)
	}
}
