package game

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/gizmo-platform/gameday/modules/team"
	"github.com/gizmo-platform/gameday/pkg/db"
)

// seedScoreboard builds a flat (not division aware) active phase over
// six scored teams: four in Open and two in Junior, plus an "Empty"
// division with no teams.  Scores descend in team order, so within
// Open the order is teams 0, 2, 4, 5 and within Junior 1, 3.
func seedScoreboard(t *testing.T, d *db.DB) (GamePhase, []team.Team, team.Division) {
	t.Helper()
	teams := seedTeams(t, d, 6)
	junior := team.Division{Name: "Junior"}
	if err := d.Create(&junior).Error; err != nil {
		t.Fatalf("create division: %v", err)
	}
	if err := d.Create(&team.Division{Name: "Empty"}).Error; err != nil {
		t.Fatalf("create division: %v", err)
	}
	for _, i := range []int{1, 3} {
		if err := d.Model(&team.Team{}).Where("id = ?", teams[i].ID).Update("division_id", junior.ID).Error; err != nil {
			t.Fatalf("move team: %v", err)
		}
	}
	phase := seedRankedPhase(t, d, GamePhase{Name: "Seeding", ScoreSummation: "Total", Active: true}, teams)
	return phase, teams, junior
}

func scoreboardData(t *testing.T, m *Module, query string) scoreboardDataResponse {
	t.Helper()
	code, body, _ := routerReq(t, m, nil, http.MethodGet, "/ui/mod/game/scoreboard/data?"+query, "")
	if code != http.StatusOK {
		t.Fatalf("data?%s = %d: %s", query, code, body)
	}
	var resp scoreboardDataResponse
	if err := json.Unmarshal([]byte(body), &resp); err != nil {
		t.Fatalf("decode data?%s: %v\n%s", query, err, body)
	}
	return resp
}

type rankedTeam struct {
	Rank   int
	Number int
}

func groupRanks(g scoreboardGroup) []rankedTeam {
	out := []rankedTeam{}
	for _, r := range g.Rows {
		out = append(out, rankedTeam{r.Rank, r.Team.Number})
	}
	return out
}

func wantRanks(teams []team.Team, idx ...int) []rankedTeam {
	out := []rankedTeam{}
	for i, ti := range idx {
		out = append(out, rankedTeam{i + 1, teams[ti].Number})
	}
	return out
}

func TestScoreboardDataDefault(t *testing.T) {
	m, d := newTestModule(t)
	phase, teams, _ := seedScoreboard(t, d)

	for _, q := range []string{"", fmt.Sprintf("phase=%d", phase.ID)} {
		resp := scoreboardData(t, m, q)
		if resp.Phase != "Seeding" {
			t.Errorf("data?%s phase = %q, want Seeding", q, resp.Phase)
		}
		if len(resp.Groups) != 1 || resp.Groups[0].Division != "" {
			t.Fatalf("data?%s groups = %+v, want one whole-field group", q, resp.Groups)
		}
		got := groupRanks(resp.Groups[0])
		want := wantRanks(teams, 0, 1, 2, 3, 4, 5)
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("data?%s ranks = %v, want %v", q, got, want)
		}
	}
}

// TestScoreboardDataDivisionResolves verifies ?division= finds the
// division by exact name, by name in another case or with stray
// spaces, and by ID, always answering under the canonical name.
func TestScoreboardDataDivisionResolves(t *testing.T) {
	m, d := newTestModule(t)
	_, teams, junior := seedScoreboard(t, d)

	for _, raw := range []string{"Junior", "junior", "  JUNIOR ", fmt.Sprint(junior.ID)} {
		resp := scoreboardData(t, m, "division="+url.QueryEscape(raw))
		if resp.Message != "" {
			t.Errorf("division=%q message = %q", raw, resp.Message)
		}
		if len(resp.Groups) != 1 || resp.Groups[0].Division != "Junior" {
			t.Fatalf("division=%q groups = %+v, want one Junior group", raw, resp.Groups)
		}
		if got, want := groupRanks(resp.Groups[0]), wantRanks(teams, 1, 3); fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("division=%q ranks = %v, want %v", raw, got, want)
		}
	}

	resp := scoreboardData(t, m, "division=Nope")
	if len(resp.Groups) != 0 || !strings.Contains(resp.Message, `"Nope"`) {
		t.Errorf("unknown division = %+v, want a message naming it and no groups", resp)
	}
}

// TestScoreboardDataByDivision verifies ?by=division splits a flat
// phase into one table per division with scores, each ranked from 1.
func TestScoreboardDataByDivision(t *testing.T) {
	m, d := newTestModule(t)
	_, teams, _ := seedScoreboard(t, d)

	resp := scoreboardData(t, m, "by=division")
	var names []string
	for _, g := range resp.Groups {
		names = append(names, g.Division)
	}
	if fmt.Sprint(names) != "[Open Junior]" {
		t.Fatalf("divisions = %v, want [Open Junior] (division ID order, Empty dropped)", names)
	}
	if got, want := groupRanks(resp.Groups[1]), wantRanks(teams, 1, 3); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("Junior ranks = %v, want %v", got, want)
	}
	if got, want := groupRanks(resp.Groups[0]), wantRanks(teams, 0, 2, 4, 5); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("Open ranks = %v, want %v", got, want)
	}

	// A pinned division wins over by=division.
	resp = scoreboardData(t, m, "by=division&division=Open")
	if len(resp.Groups) != 1 || resp.Groups[0].Division != "Open" {
		t.Errorf("division+by groups = %+v, want only Open", resp.Groups)
	}
}

// TestScoreboardDataNamesActivePhase verifies a board with no ?phase=
// names the active phase even when it has no scores, which is what an
// untitled empty board used to hide.
func TestScoreboardDataNamesActivePhase(t *testing.T) {
	m, d := newTestModule(t)
	phase, _, _ := seedScoreboard(t, d)
	if err := d.Model(&GamePhase{}).Where("id = ?", phase.ID).Update("active", false).Error; err != nil {
		t.Fatalf("deactivate: %v", err)
	}
	if err := d.Create(&GamePhase{Name: "Wildcard", ScoreSummation: "Total", Active: true}).Error; err != nil {
		t.Fatalf("create phase: %v", err)
	}

	resp := scoreboardData(t, m, "division=Open")
	if resp.Phase != "Wildcard" {
		t.Errorf("phase = %q, want Wildcard", resp.Phase)
	}
	if len(resp.Groups) != 1 || len(resp.Groups[0].Rows) != 0 {
		t.Errorf("groups = %+v, want one empty Open group", resp.Groups)
	}
}

func TestScoreboardDataHidden(t *testing.T) {
	m, d := newTestModule(t)
	phase, _, _ := seedScoreboard(t, d)
	if err := d.Model(&GamePhase{}).Where("id = ?", phase.ID).Update("hide_scores", true).Error; err != nil {
		t.Fatalf("hide: %v", err)
	}

	resp := scoreboardData(t, m, "by=division")
	if !resp.Hidden || resp.Phase != "Seeding" || len(resp.Groups) != 0 {
		t.Errorf("hidden response = %+v, want hidden, named, and no groups", resp)
	}
}

func TestScoreboardPageHasTitle(t *testing.T) {
	m, _ := newTestModule(t)
	code, body, _ := routerReq(t, m, nil, http.MethodGet, "/ui/mod/game/scoreboard?by=division", "")
	if code != http.StatusOK {
		t.Fatalf("page = %d", code)
	}
	for _, want := range []string{`id="board-heading"`, `id="board-progress"`, "function buildSlides", "/ui/mod/game/scoreboard/data"} {
		if !strings.Contains(body, want) {
			t.Errorf("page missing %q", want)
		}
	}
}
