package game

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/gizmo-platform/gameday/modules"
	"github.com/gizmo-platform/gameday/pkg/db"
	"github.com/gizmo-platform/gameday/pkg/web"
)

// createPlatePhase creates a phase, optionally the active one.
func createPlatePhase(t *testing.T, d *db.DB, name string, active bool) GamePhase {
	t.Helper()

	phase := GamePhase{Name: name, Active: active}
	if err := d.Create(&phase).Error; err != nil {
		t.Fatalf("create phase: %v", err)
	}
	return phase
}

// createPlatePosition creates a position carrying the byte2bite red
// and blue color pairs, so tests assert against real Color2 tints.
func createPlatePosition(t *testing.T, d *db.DB, name, color1, color2 string) FieldPosition {
	t.Helper()

	pos := FieldPosition{Name: name, Color1: color1, Color2: color2}
	if err := d.Create(&pos).Error; err != nil {
		t.Fatalf("create position: %v", err)
	}
	return pos
}

// createPlatePlacement records one team in one match slot.
func createPlatePlacement(t *testing.T, d *db.DB, phaseID, fieldID, teamID uint, round, match int, pos FieldPosition, state MatchState) {
	t.Helper()

	p := MatchPlacement{
		Round:      round,
		Match:      match,
		PhaseID:    phaseID,
		TeamID:     teamID,
		FieldID:    fieldID,
		PositionID: pos.ID,
		State:      state,
	}
	if err := d.Create(&p).Error; err != nil {
		t.Fatalf("create placement: %v", err)
	}
}

// seedPlateMatch seeds an active phase with one scheduled two-position
// match (round 1, match 7) on a field named Arena.
func seedPlateMatch(t *testing.T) (*Module, *db.DB, Field, GamePhase) {
	t.Helper()

	m, d := newTestModule(t)
	field := Field{Name: "Arena"}
	if err := d.Create(&field).Error; err != nil {
		t.Fatalf("create field: %v", err)
	}
	red := createPlatePosition(t, d, "Red", "ec5e5e", "f4a2a2")
	blue := createPlatePosition(t, d, "Blue", "5b7ab6", "9fb1d4")
	phase := createPlatePhase(t, d, "seeding", true)
	teams := seedTeams(t, d, 2)
	createPlatePlacement(t, d, phase.ID, field.ID, teams[0].ID, 1, 7, red, MatchStateScheduled)
	createPlatePlacement(t, d, phase.ID, field.ID, teams[1].ID, 1, 7, blue, MatchStateScheduled)
	return m, d, field, phase
}

// plateDeclarations returns the declaration blocks of every rule in a plate
// page's <style> whose selector list names the given selector, so a test can
// compare what two boxes are actually told rather than grep the whole page.
func plateDeclarations(t *testing.T, body string, selector string) []string {
	t.Helper()

	start := strings.Index(body, "<style>")
	end := strings.Index(body, "</style>")
	if start < 0 || end < start {
		t.Fatalf("plate page has no <style> block")
	}
	var blocks []string
	for _, rule := range strings.Split(body[start+len("<style>"):end], "}") {
		parts := strings.SplitN(rule, "{", 2)
		if len(parts) != 2 {
			continue
		}
		for _, sel := range strings.Split(parts[0], ",") {
			if strings.TrimSpace(sel) == selector {
				blocks = append(blocks, parts[1])
				break
			}
		}
	}
	if len(blocks) == 0 {
		t.Fatalf("no CSS rule for %q in plate page", selector)
	}
	return blocks
}

func TestFieldPlateCurrentMatch(t *testing.T) {
	t.Run("no active phase yields nothing", func(t *testing.T) {
		m, _ := newTestModule(t)
		plate, err := m.fieldPlateCurrentMatch(context.Background(), 1)
		if err != nil {
			t.Fatalf("fieldPlateCurrentMatch: %v", err)
		}
		if plate != nil {
			t.Fatalf("expected nil plate without an active phase, got %+v", plate)
		}
	})

	t.Run("skips finished matches, picks the lowest remaining", func(t *testing.T) {
		m, d := newTestModule(t)
		field := Field{Name: "Field 1"}
		if err := d.Create(&field).Error; err != nil {
			t.Fatalf("create field: %v", err)
		}
		pos := createPlatePosition(t, d, "Red", "ec5e5e", "f4a2a2")
		phase := createPlatePhase(t, d, "seeding", true)
		teams := seedTeams(t, d, 4)

		createPlatePlacement(t, d, phase.ID, field.ID, teams[0].ID, 1, 1, pos, MatchStateComplete)
		createPlatePlacement(t, d, phase.ID, field.ID, teams[1].ID, 1, 1, pos, MatchStateComplete)
		createPlatePlacement(t, d, phase.ID, field.ID, teams[2].ID, 1, 2, pos, MatchStateScheduled)
		createPlatePlacement(t, d, phase.ID, field.ID, teams[3].ID, 1, 2, pos, MatchStateScheduled)

		plate, err := m.fieldPlateCurrentMatch(context.Background(), field.ID)
		if err != nil {
			t.Fatalf("fieldPlateCurrentMatch: %v", err)
		}
		if plate == nil {
			t.Fatal("expected the unfinished match 2 to be current")
		}
		if plate.Match != 2 {
			t.Errorf("plate.Match = %d, want 2", plate.Match)
		}
		if len(plate.Segments) != 2 {
			t.Fatalf("len(Segments) = %d, want 2", len(plate.Segments))
		}
		if plate.Segments[0].Team.Name != "Team 3" {
			t.Errorf("segment team = %q, want Team 3", plate.Segments[0].Team.Name)
		}
		if plate.Segments[0].Position.Color2 != "f4a2a2" {
			t.Errorf("segment Color2 = %q, want f4a2a2", plate.Segments[0].Position.Color2)
		}
	})

	t.Run("a partly finished match is still current", func(t *testing.T) {
		m, d := newTestModule(t)
		field := Field{Name: "Field 1"}
		if err := d.Create(&field).Error; err != nil {
			t.Fatalf("create field: %v", err)
		}
		red := createPlatePosition(t, d, "Red", "ec5e5e", "f4a2a2")
		blue := createPlatePosition(t, d, "Blue", "5b7ab6", "9fb1d4")
		phase := createPlatePhase(t, d, "seeding", true)
		teams := seedTeams(t, d, 2)

		createPlatePlacement(t, d, phase.ID, field.ID, teams[0].ID, 1, 1, red, MatchStateComplete)
		createPlatePlacement(t, d, phase.ID, field.ID, teams[1].ID, 1, 1, blue, MatchStateRunning)

		plate, err := m.fieldPlateCurrentMatch(context.Background(), field.ID)
		if err != nil {
			t.Fatalf("fieldPlateCurrentMatch: %v", err)
		}
		if plate == nil || plate.Match != 1 {
			t.Fatalf("expected match 1 to remain current, got %+v", plate)
		}
	})

	t.Run("segments keep position order regardless of insert order", func(t *testing.T) {
		m, d := newTestModule(t)
		field := Field{Name: "Field 1"}
		if err := d.Create(&field).Error; err != nil {
			t.Fatalf("create field: %v", err)
		}
		red := createPlatePosition(t, d, "Red", "ec5e5e", "f4a2a2")
		blue := createPlatePosition(t, d, "Blue", "5b7ab6", "9fb1d4")
		phase := createPlatePhase(t, d, "seeding", true)
		teams := seedTeams(t, d, 2)

		// Insert blue first so the resolver has to reorder.
		createPlatePlacement(t, d, phase.ID, field.ID, teams[1].ID, 1, 1, blue, MatchStateScheduled)
		createPlatePlacement(t, d, phase.ID, field.ID, teams[0].ID, 1, 1, red, MatchStateScheduled)

		plate, err := m.fieldPlateCurrentMatch(context.Background(), field.ID)
		if err != nil {
			t.Fatalf("fieldPlateCurrentMatch: %v", err)
		}
		if plate == nil {
			t.Fatal("expected a current match")
		}
		if len(plate.Segments) != 2 {
			t.Fatalf("len(Segments) = %d, want 2", len(plate.Segments))
		}
		if plate.Segments[0].Position.ID != red.ID || plate.Segments[1].Position.ID != blue.ID {
			t.Errorf("segments out of position order: %v then %v",
				plate.Segments[0].Position.Name, plate.Segments[1].Position.Name)
		}
	})

	t.Run("other fields' matches are ignored", func(t *testing.T) {
		m, d := newTestModule(t)
		field := Field{Name: "Idle Field"}
		if err := d.Create(&field).Error; err != nil {
			t.Fatalf("create field: %v", err)
		}
		busy := Field{Name: "Busy Field"}
		if err := d.Create(&busy).Error; err != nil {
			t.Fatalf("create field: %v", err)
		}
		pos := createPlatePosition(t, d, "Red", "ec5e5e", "f4a2a2")
		phase := createPlatePhase(t, d, "seeding", true)
		teams := seedTeams(t, d, 1)

		createPlatePlacement(t, d, phase.ID, busy.ID, teams[0].ID, 1, 1, pos, MatchStateScheduled)

		plate, err := m.fieldPlateCurrentMatch(context.Background(), field.ID)
		if err != nil {
			t.Fatalf("fieldPlateCurrentMatch: %v", err)
		}
		if plate != nil {
			t.Fatalf("expected nil plate for an idle field, got %+v", plate)
		}
	})
}

func TestFieldPlatePage(t *testing.T) {
	m, d, field, phase := seedPlateMatch(t)
	url := "/ui/mod/game/plates/field/" + strconv.FormatUint(uint64(field.ID), 10)

	code, body, _ := routerReq(t, m, nil, http.MethodGet, url, "")
	if code != http.StatusOK {
		t.Fatalf("field plate = %d, want 200: %s", code, body)
	}
	for _, want := range []string{
		"background-color: #f4a2a2",
		"background-color: #9fb1d4",
		"color: black",
		"white-space: nowrap",
		"text-overflow: ellipsis",
		"bottom: 0",
		"Team 1",
		"Team 2",
		"Arena",
		"/data",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("plate page missing %q", want)
		}
	}

	t.Run("every box in the bar shares one text size and line", func(t *testing.T) {
		// A lower third reads as one band only when the field name and the
		// team names sit on a single baseline, which holds when both boxes
		// take the bar's font size, one line-height, and one padding. The
		// field name is differentiated by weight alone.
		blocks := []struct {
			selector string
			css      string
		}{
			{".plate-field", strings.Join(plateDeclarations(t, body, ".plate-field"), "")},
			{".plate-segment", strings.Join(plateDeclarations(t, body, ".plate-segment"), "")},
		}
		for _, box := range blocks {
			if !strings.Contains(box.css, "font-size: 1em") {
				t.Errorf("%s must use the bar's font size so its baseline matches the other boxes: %s", box.selector, box.css)
			}
			if strings.Contains(box.css, "align-self") {
				t.Errorf("%s must not override the bar's stretch alignment, which keeps the box tops level: %s", box.selector, box.css)
			}
			for _, want := range []string{"line-height: 1.3", "padding: 0.4em 0.75em"} {
				if !strings.Contains(box.css, want) {
					t.Errorf("%s missing %q: %s", box.selector, want, box.css)
				}
			}
		}
		if strings.Contains(body, "1.16em") {
			t.Error("plate CSS must not enlarge one box's text past the others")
		}
	})

	t.Run("no current match leaves the page black", func(t *testing.T) {
		if err := d.Model(&GamePhase{}).Where("id = ?", phase.ID).Update("active", false).Error; err != nil {
			t.Fatalf("deactivate phase: %v", err)
		}
		code, body, _ := routerReq(t, m, nil, http.MethodGet, url, "")
		if code != http.StatusOK {
			t.Fatalf("idle field plate = %d, want 200", code)
		}
		if strings.Contains(body, `id="plate-bar"`) {
			t.Error("idle plate page must render no bar")
		}
		if !strings.Contains(body, "background: #000") {
			t.Error("plate page must pin a pure black background")
		}
	})

	t.Run("unknown field renders the error page", func(t *testing.T) {
		code, body, _ := routerReq(t, m, nil, http.MethodGet,
			"/ui/mod/game/plates/field/999999", "")
		if code != http.StatusOK {
			t.Fatalf("bogus field plate = %d, want 200 error page", code)
		}
		if !strings.Contains(body, "Internal Error") {
			t.Error("bogus field plate did not render the internal error page")
		}
	})
}

func TestFieldPlateData(t *testing.T) {
	m, d, field, phase := seedPlateMatch(t)
	url := "/ui/mod/game/plates/field/" + strconv.FormatUint(uint64(field.ID), 10) + "/data"

	code, body, hdr := routerReq(t, m, nil, http.MethodGet, url, "")
	if code != http.StatusOK {
		t.Fatalf("plate data = %d, want 200: %s", code, body)
	}
	if ct := hdr.Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}
	var data fieldPlateData
	if err := json.Unmarshal([]byte(body), &data); err != nil {
		t.Fatalf("decode plate data: %v", err)
	}
	if !data.Current {
		t.Error("expected current = true for the scheduled match")
	}
	if data.Field != "Arena" || data.Match != 7 {
		t.Errorf("data.Field/Match = %q/%d, want Arena/7", data.Field, data.Match)
	}
	if len(data.Segments) != 2 {
		t.Fatalf("len(Segments) = %d, want 2", len(data.Segments))
	}
	if data.Segments[0].Color != "f4a2a2" {
		t.Errorf("segment 0 color = %q, want f4a2a2", data.Segments[0].Color)
	}
	if data.Segments[0].Team == nil || data.Segments[0].Team.Name != "Team 1" {
		t.Errorf("segment 0 team = %+v, want Team 1", data.Segments[0].Team)
	}
	if data.Segments[1].Color != "9fb1d4" {
		t.Errorf("segment 1 color = %q, want 9fb1d4", data.Segments[1].Color)
	}

	t.Run("no active phase reports current false", func(t *testing.T) {
		if err := d.Model(&GamePhase{}).Where("id = ?", phase.ID).Update("active", false).Error; err != nil {
			t.Fatalf("deactivate phase: %v", err)
		}
		code, body, _ := routerReq(t, m, nil, http.MethodGet, url, "")
		if code != http.StatusOK {
			t.Fatalf("idle plate data = %d, want 200", code)
		}
		var idle fieldPlateData
		if err := json.Unmarshal([]byte(body), &idle); err != nil {
			t.Fatalf("decode idle plate data: %v", err)
		}
		if idle.Current {
			t.Error("expected current = false without an active phase")
		}
		if idle.Field != "Arena" {
			t.Errorf("idle Field = %q, want Arena", idle.Field)
		}
		if len(idle.Segments) != 0 {
			t.Errorf("idle Segments = %d, want 0", len(idle.Segments))
		}
	})

	t.Run("unknown field is a JSON 404", func(t *testing.T) {
		code, body, _ := routerReq(t, m, nil, http.MethodGet,
			"/ui/mod/game/plates/field/999999/data", "")
		if code != http.StatusNotFound {
			t.Fatalf("bogus plate data = %d, want 404", code)
		}
		if !strings.Contains(body, "field not found") {
			t.Errorf("bogus plate data body = %q, want field not found", body)
		}
	})
}

func TestPlatesIndexPage(t *testing.T) {
	m, d, field, _ := seedPlateMatch(t)
	idle := Field{Name: "Quiet Field"}
	if err := d.Create(&idle).Error; err != nil {
		t.Fatalf("create field: %v", err)
	}

	code, body, _ := routerReq(t, m, nil, http.MethodGet, "/ui/mod/game/plates", "")
	if code != http.StatusOK {
		t.Fatalf("plates index = %d, want 200: %s", code, body)
	}
	for _, want := range []string{
		"Match Plates",
		"/ui/mod/game/plates/match",
		"Field Plates",
		"Arena",
		"Quiet Field",
		"/ui/mod/game/plates/field/" + strconv.FormatUint(uint64(field.ID), 10),
		"/ui/mod/game/plates/field/" + strconv.FormatUint(uint64(idle.ID), 10),
	} {
		if !strings.Contains(body, want) {
			t.Errorf("plates index missing %q", want)
		}
	}
	// Four dash rows: Quiet Field and the Field 1 that Migrate seeds,
	// both idle, plus the two queue offsets that step past the phase's
	// single match. The live Arena row shows its match number instead,
	// as does queue offset 1.
	if got := strings.Count(body, "&mdash;"); got != 4 {
		t.Errorf("dash count = %d, want 4 (two idle fields, two empty queue offsets)", got)
	}
}

func TestPlatesNav(t *testing.T) {
	m, _ := newTestModule(t)

	var found *web.NavChild
	for _, el := range m.NavList("/ui/mod/game") {
		for i := range el.Children {
			if el.Children[i].Text == "Plates" {
				child := el.Children[i]
				found = &child
			}
		}
	}
	if found == nil {
		t.Fatal("onsite nav missing the Plates entry")
	}
	if found.Target != "/ui/mod/game/plates" {
		t.Errorf("Plates target = %q, want /ui/mod/game/plates", found.Target)
	}
	if found.Permission != (web.Permission{}) {
		t.Error("Plates nav entry must not require a permission")
	}

	cm := New("cloud", m.db, m.ws, modules.ModuleDeps{"team": m.tm.(modules.Web)})
	if cm == nil {
		t.Fatal("cloud game.New failed")
	}
	for _, el := range cm.NavList("/ui/mod/game") {
		for _, child := range el.Children {
			if child.Text == "Plates" {
				t.Error("cloud nav must not carry the onsite-only Plates entry")
			}
		}
	}
}
