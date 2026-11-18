package game

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestMatchPlateCurrent(t *testing.T) {
	t.Run("no active phase yields nothing", func(t *testing.T) {
		m, _ := newTestModule(t)
		plate, err := m.matchPlateCurrent(context.Background())
		if err != nil {
			t.Fatalf("matchPlateCurrent: %v", err)
		}
		if plate != nil {
			t.Fatalf("expected nil plate without an active phase, got %+v", plate)
		}
	})

	t.Run("lowest unfinished match across all fields", func(t *testing.T) {
		m, d := newTestModule(t)
		a := Field{Name: "Field A"}
		if err := d.Create(&a).Error; err != nil {
			t.Fatalf("create field: %v", err)
		}
		b := Field{Name: "Field B"}
		if err := d.Create(&b).Error; err != nil {
			t.Fatalf("create field: %v", err)
		}
		red := createPlatePosition(t, d, "Red", "ec5e5e", "f4a2a2")
		phase := createPlatePhase(t, d, "Seeding", true)
		teams := seedTeams(t, d, 4)

		createPlatePlacement(t, d, phase.ID, a.ID, teams[0].ID, 2, 5, red, MatchStateComplete)
		createPlatePlacement(t, d, phase.ID, b.ID, teams[1].ID, 2, 5, red, MatchStateComplete)
		createPlatePlacement(t, d, phase.ID, b.ID, teams[2].ID, 2, 6, red, MatchStateScheduled)
		createPlatePlacement(t, d, phase.ID, a.ID, teams[3].ID, 2, 7, red, MatchStateScheduled)

		plate, err := m.matchPlateCurrent(context.Background())
		if err != nil {
			t.Fatalf("matchPlateCurrent: %v", err)
		}
		if plate == nil {
			t.Fatal("expected a current match")
		}
		if plate.Match != 6 || plate.Round != 2 || plate.Phase != "Seeding" {
			t.Errorf("plate = %+v, want match 6 round 2 Seeding", plate)
		}
	})

	t.Run("a partly finished match is current", func(t *testing.T) {
		m, d := newTestModule(t)
		field := Field{Name: "Field A"}
		if err := d.Create(&field).Error; err != nil {
			t.Fatalf("create field: %v", err)
		}
		red := createPlatePosition(t, d, "Red", "ec5e5e", "f4a2a2")
		phase := createPlatePhase(t, d, "Seeding", true)
		teams := seedTeams(t, d, 2)

		createPlatePlacement(t, d, phase.ID, field.ID, teams[0].ID, 1, 3, red, MatchStateComplete)
		createPlatePlacement(t, d, phase.ID, field.ID, teams[1].ID, 1, 3, red, MatchStateScorable)

		plate, err := m.matchPlateCurrent(context.Background())
		if err != nil {
			t.Fatalf("matchPlateCurrent: %v", err)
		}
		if plate == nil || plate.Match != 3 {
			t.Fatalf("expected match 3 (Scorable is non-terminal), got %+v", plate)
		}
	})

	t.Run("inactive phases are ignored", func(t *testing.T) {
		m, d := newTestModule(t)
		field := Field{Name: "Field A"}
		if err := d.Create(&field).Error; err != nil {
			t.Fatalf("create field: %v", err)
		}
		red := createPlatePosition(t, d, "Red", "ec5e5e", "f4a2a2")
		idle := createPlatePhase(t, d, "Practice", false)
		active := createPlatePhase(t, d, "Seeding", true)
		teams := seedTeams(t, d, 2)

		createPlatePlacement(t, d, idle.ID, field.ID, teams[0].ID, 1, 1, red, MatchStateScheduled)
		createPlatePlacement(t, d, active.ID, field.ID, teams[1].ID, 1, 9, red, MatchStateScheduled)

		plate, err := m.matchPlateCurrent(context.Background())
		if err != nil {
			t.Fatalf("matchPlateCurrent: %v", err)
		}
		if plate == nil || plate.Match != 9 || plate.Phase != "Seeding" {
			t.Fatalf("expected match 9 of Seeding, got %+v", plate)
		}
	})
}

// seedMatchPlateMatch seeds an active "Seeding" phase with match 12
// scheduled on the first field.
func seedMatchPlateMatch(t *testing.T) (*Module, GamePhase) {
	t.Helper()

	m, d := newTestModule(t)
	red := createPlatePosition(t, d, "Red", "ec5e5e", "f4a2a2")
	phase := createPlatePhase(t, d, "Seeding", true)
	teams := seedTeams(t, d, 2)
	createPlatePlacement(t, d, phase.ID, 1, teams[0].ID, 2, 12, red, MatchStateScheduled)
	return m, phase
}

func TestMatchPlatePage(t *testing.T) {
	m, phase := seedMatchPlateMatch(t)

	code, body, _ := routerReq(t, m, nil, http.MethodGet, "/ui/mod/game/plates/match", "")
	if code != http.StatusOK {
		t.Fatalf("match plate = %d, want 200: %s", code, body)
	}
	for _, want := range []string{
		`class="match-plate"`,
		`class="match-number"`,
		`>12<`,
		"Seeding",
		"inset: 0",
		"background: #000",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("match plate page missing %q", want)
		}
	}

	t.Run("no current match leaves the page black", func(t *testing.T) {
		if err := m.db.Model(&GamePhase{}).Where("id = ?", phase.ID).Update("active", false).Error; err != nil {
			t.Fatalf("deactivate phase: %v", err)
		}
		code, body, _ := routerReq(t, m, nil, http.MethodGet, "/ui/mod/game/plates/match", "")
		if code != http.StatusOK {
			t.Fatalf("idle match plate = %d, want 200", code)
		}
		if strings.Contains(body, `id="match-plate"`) {
			t.Error("idle match plate must render no graphic")
		}
	})
}

func TestMatchPlateData(t *testing.T) {
	m, phase := seedMatchPlateMatch(t)

	code, body, hdr := routerReq(t, m, nil, http.MethodGet, "/ui/mod/game/plates/match/data", "")
	if code != http.StatusOK {
		t.Fatalf("match plate data = %d, want 200: %s", code, body)
	}
	if ct := hdr.Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}
	var data matchPlateData
	if err := json.Unmarshal([]byte(body), &data); err != nil {
		t.Fatalf("decode match plate data: %v", err)
	}
	if !data.Current || data.Phase != "Seeding" || data.Match != 12 || data.Round != 2 {
		t.Errorf("data = %+v, want current Seeding round 2 match 12", data)
	}

	t.Run("no active phase reports current false", func(t *testing.T) {
		if err := m.db.Model(&GamePhase{}).Where("id = ?", phase.ID).Update("active", false).Error; err != nil {
			t.Fatalf("deactivate phase: %v", err)
		}
		code, body, _ := routerReq(t, m, nil, http.MethodGet, "/ui/mod/game/plates/match/data", "")
		if code != http.StatusOK {
			t.Fatalf("idle match plate data = %d, want 200", code)
		}
		var idle matchPlateData
		if err := json.Unmarshal([]byte(body), &idle); err != nil {
			t.Fatalf("decode idle match plate data: %v", err)
		}
		if idle.Current || idle.Match != 0 || idle.Phase != "" {
			t.Errorf("idle data = %+v, want current false and no phase or match", idle)
		}
	})
}
