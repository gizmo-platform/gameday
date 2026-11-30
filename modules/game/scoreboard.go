package game

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"github.com/flosch/pongo2/v6"
	"github.com/the-maldridge/authware"
	"gorm.io/gorm"

	"github.com/gizmo-platform/gameday/modules/team"
)

// scoreboardDataResponse is the scoreboard page's poll payload.  It
// always names the phase it answers for, because a board left without
// ?phase= follows the active phase and the display must say which one
// that is (an empty board on a scoreless phase is otherwise
// indistinguishable from a broken filter).
type scoreboardDataResponse struct {
	Hidden  bool              `json:"hidden,omitempty"`
	Message string            `json:"message,omitempty"`
	Phase   string            `json:"phase"`
	Groups  []scoreboardGroup `json:"groups"`
}

// scoreboardGroup is one ranked table on the board: the whole field
// (Division "") or one division, ranked from 1 within it.
type scoreboardGroup struct {
	Division string       `json:"division"`
	Rows     []RankingRow `json:"rows"`
}

func (m *Module) uiViewScoreboard(w http.ResponseWriter, r *http.Request) {
	m.ws.DoTemplate(w, r, "views/game/scoreboard.p2", nil)
}

// resolveScoreboardDivision finds the division a ?division= value
// names: trimmed, then by exact name, then by name ignoring case, then
// by numeric ID.  ok is false when nothing matches.
func (m *Module) resolveScoreboardDivision(ctx context.Context, raw string) (team.Division, bool, error) {
	want := strings.TrimSpace(raw)
	divisions, err := gorm.G[team.Division](m.db.DB).Find(ctx)
	if err != nil {
		return team.Division{}, false, err
	}
	for _, d := range divisions {
		if d.Name == want {
			return d, true, nil
		}
	}
	for _, d := range divisions {
		if strings.EqualFold(d.Name, want) {
			return d, true, nil
		}
	}
	if id, err := strconv.ParseUint(want, 10, 64); err == nil {
		for _, d := range divisions {
			if uint64(d.ID) == id {
				return d, true, nil
			}
		}
	}
	return team.Division{}, false, nil
}

// scoreboardGroups builds the board's tables for one phase.  A
// ?division= value narrows the board to that division; ?by=division
// splits it into one table per division that has scores, whether or not
// the phase itself is division aware, so a flat seeding phase can show
// each division its own standings.  ?division= wins when both are set.
// A non-empty message means there is nothing to rank and says why.
func (m *Module) scoreboardGroups(ctx context.Context, phase GamePhase, division, by string) ([]scoreboardGroup, string, error) {
	if strings.TrimSpace(division) != "" {
		d, ok, err := m.resolveScoreboardDivision(ctx, division)
		if err != nil {
			return nil, "", err
		}
		if !ok {
			return []scoreboardGroup{}, fmt.Sprintf("No division named %q", strings.TrimSpace(division)), nil
		}
		rows, err := m.scoreboardRankings(ctx, phase.ID, d.Name)
		if err != nil {
			return nil, "", err
		}
		return []scoreboardGroup{{Division: d.Name, Rows: rows}}, "", nil
	}

	if strings.EqualFold(strings.TrimSpace(by), "division") {
		divisions, err := gorm.G[team.Division](m.db.DB).Find(ctx)
		if err != nil {
			return nil, "", err
		}
		sort.Slice(divisions, func(i, j int) bool { return divisions[i].Name < divisions[j].Name })
		groups := []scoreboardGroup{}
		for _, d := range divisions {
			rows, err := m.scoreboardRankings(ctx, phase.ID, d.Name)
			if err != nil {
				return nil, "", err
			}
			if len(rows) == 0 {
				continue
			}
			groups = append(groups, scoreboardGroup{Division: d.Name, Rows: rows})
		}
		return groups, "", nil
	}

	rows, err := m.scoreboardRankings(ctx, phase.ID, "")
	if err != nil {
		return nil, "", err
	}
	return []scoreboardGroup{{Rows: rows}}, "", nil
}

func (m *Module) uiViewScoreboardData(w http.ResponseWriter, r *http.Request) {
	// Get the active phase if none was specified
	phaseID := m.ws.StrToUint(r.URL.Query().Get("phase"))

	var phase GamePhase
	var err error
	if phaseID == 0 {
		phase, err = gorm.G[GamePhase](m.db.DB).Where("active = true").First(r.Context())
	} else {
		phase, err = gorm.G[GamePhase](m.db.DB).Where(&GamePhase{ID: phaseID}).First(r.Context())
	}
	if err != nil {
		slog.Error("Error fetching phase", "error", err)
		m.ws.DoTemplate(w, r, "errors/internal.p2", pongo2.Context{"error": err})
		return
	}

	resp := scoreboardDataResponse{Phase: phase.Name, Groups: []scoreboardGroup{}}

	// Check if scores are hidden for this phase
	_, loggedIn := r.Context().Value(authware.UserKey{}).(authware.User)
	if phase.HideScores && !loggedIn {
		resp.Hidden = true
		resp.Message = "Scores are currently hidden for this phase."
	} else {
		groups, msg, err := m.scoreboardGroups(r.Context(), phase, r.URL.Query().Get("division"), r.URL.Query().Get("by"))
		if err != nil {
			slog.Error("Error retrieving scoreboard data", "error", err)
			m.ws.DoTemplate(w, r, "errors/internal.p2", pongo2.Context{"error": err})
			return
		}
		resp.Groups = groups
		resp.Message = msg
	}

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(resp); err != nil {
		slog.Error("Error sending scoreboard data", "error", err)
	}
}
