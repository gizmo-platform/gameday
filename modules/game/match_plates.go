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

// matchPlateCurrent resolves the match the plate shows, following the
// match clock rather than the scorecards: the match with a Running
// placement in the active phase while a run is on, otherwise the
// match the clock's next run will act on (the operator's next-match
// pointer, then the lowest match still Scheduled, Queued or Running;
// see computeClockTargets).  It deliberately ignores Scorable: a match
// whose run has ended but whose scorecards are not in yet is no longer
// the match on the field, and keying on scored state held the plate on
// an old match while the clock ran later ones.  A missing active phase
// or no remaining match is (nil, nil), not an error.
func (m *Module) matchPlateCurrent(ctx context.Context) (*matchPlate, error) {
	phase, err := m.activePhase(ctx)
	if err != nil || phase == nil {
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

	match := 0
	for _, p := range placements {
		if p.State == MatchStateRunning {
			match = p.Match
			break
		}
	}
	if match == 0 {
		nums, err := m.nonTerminalMatchNumbers(ctx, phase.ID)
		if err != nil {
			return nil, err
		}
		cs, err := m.clockSettings(ctx)
		if err != nil && !errors.Is(err, errClockNotConfigured) {
			return nil, err
		}
		match, _ = computeClockTargets(m.clockNextMatchOverride(ctx, cs, phase.ID), nums)
	}
	if match == 0 {
		return nil, nil
	}

	for _, p := range placements {
		if p.Match == match {
			return &matchPlate{Phase: phase.Name, Round: p.Round, Match: match}, nil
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
