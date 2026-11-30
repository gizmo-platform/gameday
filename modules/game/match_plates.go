package game

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"sort"

	"github.com/flosch/pongo2/v6"
	"gorm.io/gorm"
)

// The match plate is a full-screen video composite graphic: the active
// phase's current match number dead-center as the focus, with the phase
// identifier smaller beneath it. Like the field plates it is unlinked,
// unauthenticated, pure black outside the graphic, and polls for
// updates, so a production machine can leave it open all event.

// matchPlate is the resolved center element: the active phase's name
// and its current match. A zero Match means there is nothing to show
// and the plate page stays fully black.
type matchPlate struct {
	Phase string
	Round int
	Match int
}

// matchPlateCurrent resolves the current match of the active phase
// across every field: the lowest match number with at least one
// non-terminal placement, the same rule fieldPlateCurrentMatch applies
// per field. A missing active phase or no remaining match is
// (nil, nil), not an error.
func (m *Module) matchPlateCurrent(ctx context.Context) (*matchPlate, error) {
	phase, err := gorm.G[GamePhase](m.db.DB).Where("active = true").First(ctx)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}

	placements, err := gorm.G[MatchPlacement](m.db.DB).
		Where("phase_id = ?", phase.ID).
		Find(ctx)
	if err != nil {
		return nil, err
	}
	sort.Slice(placements, func(i, j int) bool {
		return placements[i].Match < placements[j].Match
	})

	for _, p := range placements {
		if !p.State.Scored() {
			return &matchPlate{Phase: phase.Name, Round: p.Round, Match: p.Match}, nil
		}
	}
	return nil, nil
}

// matchPlateData is the polling payload for the match plate. With no
// current match the plate is only {"current": false} and the page
// empties the graphic.
type matchPlateData struct {
	Current bool   `json:"current"`
	Phase   string `json:"phase,omitempty"`
	Round   int    `json:"round"`
	Match   int    `json:"match"`
}

// uiViewMatchPlate renders the centered match number for use as a
// browser source. The server paints the current match so the graphic
// is correct before any JavaScript runs.
func (m *Module) uiViewMatchPlate(w http.ResponseWriter, r *http.Request) {
	plate, err := m.matchPlateCurrent(r.Context())
	if err != nil {
		slog.Error("Error resolving match plate", "error", err)
		m.ws.DoTemplate(w, r, "errors/internal.p2", pongo2.Context{"error": err})
		return
	}
	if plate == nil {
		plate = &matchPlate{}
	}

	m.ws.DoTemplate(w, r, "views/game/match_plate.p2", pongo2.Context{
		"plate":     *plate,
		"plateMode": plateMode(r),
	})
}

// uiViewMatchPlateData serves the match plate page's polling payload.
func (m *Module) uiViewMatchPlateData(w http.ResponseWriter, r *http.Request) {
	plate, err := m.matchPlateCurrent(r.Context())
	if err != nil {
		slog.Error("Error resolving match plate", "error", err)
		jsonWriteError(w, http.StatusInternalServerError, "plate lookup failed")
		return
	}

	data := matchPlateData{}
	if plate != nil {
		data.Current = true
		data.Phase = plate.Phase
		data.Round = plate.Round
		data.Match = plate.Match
	}

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(data); err != nil {
		slog.Error("Error sending match plate data", "error", err)
	}
}
