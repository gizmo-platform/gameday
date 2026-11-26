package game

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/gizmo-platform/gameday/pkg/db"
)

// queueFixture seeds two fields and an active "seeding" phase with four
// matches: match 5 is Running (the match the clock is on), 6 is Queued,
// and 7 and 8 are still Scheduled. The clock's next-match pointer sits
// on 6, exactly where starting match 5 leaves it, and every match puts
// two teams on each field, so queue offset 1 names match 6 and its four
// teams.
func queueFixture(t *testing.T) (*Module, *db.DB, GamePhase) {
	t.Helper()

	m, d := newTestModule(t)
	arena := Field{Name: "Arena"}
	if err := d.Create(&arena).Error; err != nil {
		t.Fatalf("create arena: %v", err)
	}
	annex := Field{Name: "Annex"}
	if err := d.Create(&annex).Error; err != nil {
		t.Fatalf("create annex: %v", err)
	}
	red := createPlatePosition(t, d, "Red", "ec5e5e", "f4a2a2")
	blue := createPlatePosition(t, d, "Blue", "5b7ab6", "9fb1d4")
	phase := createPlatePhase(t, d, "seeding", true)
	teams := seedTeams(t, d, 16)

	states := []MatchState{
		MatchStateRunning,
		MatchStateQueued,
		MatchStateScheduled,
		MatchStateScheduled,
	}
	next := 0
	for i, state := range states {
		for _, field := range []Field{arena, annex} {
			for _, pos := range []FieldPosition{red, blue} {
				createPlatePlacement(t, d, phase.ID, field.ID, teams[next].ID, i+1, 5+i, pos, state)
				next++
			}
		}
	}
	setClockPointer(t, m, 6, phase.ID)
	return m, d, phase
}

// setClockPointer stores the timekeeper's next-match pointer; a zero
// match clears it, as the clock does when it runs off the end.
func setClockPointer(t *testing.T, m *Module, match int, phaseID uint) {
	t.Helper()

	cs := &ClockSettings{
		ID:             ClockSettingsID,
		NextMatch:      match,
		NextMatchPhase: phaseID,
	}
	if err := db.InsertOrUpdate(context.Background(), m.db.DB, cs); err != nil {
		t.Fatalf("store clock pointer: %v", err)
	}
}

func TestQueuePlateTarget(t *testing.T) {
	t.Run("no active phase yields nothing", func(t *testing.T) {
		m, _ := newTestModule(t)
		phase, match, err := m.queuePlateTarget(context.Background(), 1)
		if err != nil {
			t.Fatalf("queuePlateTarget: %v", err)
		}
		if phase != nil || match != 0 {
			t.Fatalf("expected nothing without an active phase, got %v match %d", phase, match)
		}
	})

	t.Run("offsets step back from the running match", func(t *testing.T) {
		m, _, _ := queueFixture(t)
		for _, tc := range []struct {
			offset int
			want   int
		}{
			{1, 6},
			{2, 7},
			{3, 8},
			{4, 0},
			{9, 0},
		} {
			_, match, err := m.queuePlateTarget(context.Background(), tc.offset)
			if err != nil {
				t.Fatalf("queuePlateTarget(%d): %v", tc.offset, err)
			}
			if match != tc.want {
				t.Errorf("offset %d named match %d, want %d", tc.offset, match, tc.want)
			}
		}
	})

	t.Run("the running match is not its own queue", func(t *testing.T) {
		m, _, _ := queueFixture(t)
		_, match, err := m.queuePlateTarget(context.Background(), 1)
		if err != nil {
			t.Fatalf("queuePlateTarget: %v", err)
		}
		if match == 5 {
			t.Error("offset 1 must name the queued match, not the one on the field")
		}
	})

	t.Run("an offset below one yields nothing", func(t *testing.T) {
		m, _, _ := queueFixture(t)
		_, match, err := m.queuePlateTarget(context.Background(), 0)
		if err != nil {
			t.Fatalf("queuePlateTarget: %v", err)
		}
		if match != 0 {
			t.Errorf("offset 0 named match %d, want nothing", match)
		}
	})

	t.Run("the timekeeper's pointer moves the reference", func(t *testing.T) {
		m, _, phase := queueFixture(t)
		setClockPointer(t, m, 7, phase.ID)

		_, first, err := m.queuePlateTarget(context.Background(), 1)
		if err != nil {
			t.Fatalf("queuePlateTarget: %v", err)
		}
		if first != 7 {
			t.Errorf("offset 1 named match %d, want the match the pointer names", first)
		}
		_, second, err := m.queuePlateTarget(context.Background(), 3)
		if err != nil {
			t.Fatalf("queuePlateTarget: %v", err)
		}
		if second != 0 {
			t.Errorf("offset 3 named match %d, want nothing past the end", second)
		}
	})

	t.Run("a pointer for another phase is ignored", func(t *testing.T) {
		m, d, _ := queueFixture(t)
		other := createPlatePhase(t, d, "finals", false)
		setClockPointer(t, m, 7, other.ID)

		// Without a pointer for this phase the clock's auto rule takes
		// over, which starts the queue on the match the clock will run.
		_, match, err := m.queuePlateTarget(context.Background(), 1)
		if err != nil {
			t.Fatalf("queuePlateTarget: %v", err)
		}
		if match != 5 {
			t.Errorf("offset 1 named match %d, want the lowest unfinished match", match)
		}
	})

	t.Run("the queue steps up when the running match ends", func(t *testing.T) {
		m, d, _ := queueFixture(t)
		setClockPointer(t, m, 0, 0)

		_, match, err := m.queuePlateTarget(context.Background(), 1)
		if err != nil {
			t.Fatalf("queuePlateTarget: %v", err)
		}
		if match != 5 {
			t.Fatalf("offset 1 named match %d before the run ended, want 5", match)
		}

		if err := d.Model(&MatchPlacement{}).
			Where("match = ?", 5).
			Update("state", MatchStateScorable).Error; err != nil {
			t.Fatalf("advance match 5: %v", err)
		}
		_, match, err = m.queuePlateTarget(context.Background(), 1)
		if err != nil {
			t.Fatalf("queuePlateTarget: %v", err)
		}
		if match != 6 {
			t.Errorf("offset 1 named match %d, want 6: a finished match leaves the queue", match)
		}
	})

	t.Run("a fully scored phase yields nothing", func(t *testing.T) {
		m, d, phase := queueFixture(t)
		if err := d.Model(&MatchPlacement{}).
			Where("phase_id = ?", phase.ID).
			Update("state", MatchStateComplete).Error; err != nil {
			t.Fatalf("complete matches: %v", err)
		}

		_, match, err := m.queuePlateTarget(context.Background(), 1)
		if err != nil {
			t.Fatalf("queuePlateTarget: %v", err)
		}
		if match != 0 {
			t.Errorf("offset 1 named match %d, want nothing once the phase is done", match)
		}
	})
}

func TestQueuePlateFor(t *testing.T) {
	t.Run("groups every field of the queued match", func(t *testing.T) {
		m, _, _ := queueFixture(t)
		plate, err := m.queuePlateFor(context.Background(), 1)
		if err != nil {
			t.Fatalf("queuePlateFor: %v", err)
		}
		if plate == nil {
			t.Fatal("expected a queue plate")
		}
		if plate.Match != 6 || plate.Round != 2 || plate.Offset != 1 || plate.Phase != "seeding" {
			t.Errorf("plate = %+v, want seeding round 2 match 6 offset 1", plate)
		}
		if plate.Label != "IN QUEUE" {
			t.Errorf("label = %q, want IN QUEUE", plate.Label)
		}
		if len(plate.Fields) != 2 {
			t.Fatalf("fields = %d, want 2", len(plate.Fields))
		}
		if plate.Fields[0].Field.Name != "Arena" || plate.Fields[1].Field.Name != "Annex" {
			t.Errorf("field order = %s, %s, want Arena then Annex",
				plate.Fields[0].Field.Name, plate.Fields[1].Field.Name)
		}
		for _, group := range plate.Fields {
			if len(group.Segments) != 2 {
				t.Fatalf("%s has %d segments, want 2", group.Field.Name, len(group.Segments))
			}
			if group.Segments[0].Position.Name != "Red" || group.Segments[1].Position.Name != "Blue" {
				t.Errorf("%s position order = %s, %s, want Red then Blue",
					group.Field.Name, group.Segments[0].Position.Name, group.Segments[1].Position.Name)
			}
			if group.Segments[0].Position.Color2 != "f4a2a2" {
				t.Errorf("%s red Color2 = %q, want f4a2a2", group.Field.Name, group.Segments[0].Position.Color2)
			}
			for _, segment := range group.Segments {
				if segment.Team.ID == 0 || segment.Team.Number == 0 || segment.Team.Name == "" {
					t.Errorf("%s segment carries no team: %+v", group.Field.Name, segment)
				}
			}
		}
	})

	t.Run("a deeper offset says how far back it is", func(t *testing.T) {
		m, _, _ := queueFixture(t)
		plate, err := m.queuePlateFor(context.Background(), 3)
		if err != nil {
			t.Fatalf("queuePlateFor: %v", err)
		}
		if plate == nil {
			t.Fatal("expected a queue plate")
		}
		if plate.Match != 8 || plate.Round != 4 {
			t.Errorf("plate = %+v, want match 8 round 4", plate)
		}
		if plate.Label != "IN QUEUE 3 BACK" {
			t.Errorf("label = %q, want IN QUEUE 3 BACK", plate.Label)
		}
	})

	t.Run("nothing past the end", func(t *testing.T) {
		m, _, _ := queueFixture(t)
		plate, err := m.queuePlateFor(context.Background(), 4)
		if err != nil {
			t.Fatalf("queuePlateFor: %v", err)
		}
		if plate != nil {
			t.Fatalf("expected no plate past the end of the phase, got %+v", plate)
		}
	})
}

func TestQueuePlatePage(t *testing.T) {
	m, _, _ := queueFixture(t)

	code, body, _ := routerReq(t, m, nil, http.MethodGet, "/ui/mod/game/plates/queue/1", "")
	if code != http.StatusOK {
		t.Fatalf("queue plate = %d, want 200: %s", code, body)
	}
	for _, want := range []string{
		`id="queue-plate"`,
		"IN QUEUE",
		`class="queue-match-number"`,
		">6<",
		"Arena",
		"Annex",
		"background: #000",
		"inset: 0",
		"POLL_MS = 5000",
		"background-color: #f4a2a2",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("queue plate page missing %q", want)
		}
	}
	// The plate names the four teams due for match 6 (numbers 5
	// through 8) and none of the running match's teams.
	for _, team := range []string{">5<", ">6<", ">7<", ">8<"} {
		if !strings.Contains(body, team) {
			t.Errorf("queue plate page missing queued team number %s", team)
		}
	}
	if strings.Contains(body, ">1<") || strings.Contains(body, ">2<") {
		t.Error("queue plate must not name teams from the running match")
	}

	t.Run("a deeper offset carries its own caption", func(t *testing.T) {
		code, body, _ := routerReq(t, m, nil, http.MethodGet, "/ui/mod/game/plates/queue/3", "")
		if code != http.StatusOK {
			t.Fatalf("deep queue plate = %d, want 200: %s", code, body)
		}
		for _, want := range []string{"IN QUEUE 3 BACK", ">8<"} {
			if !strings.Contains(body, want) {
				t.Errorf("deep queue plate missing %q", want)
			}
		}
	})

	t.Run("an offset past the end leaves the page black", func(t *testing.T) {
		code, body, _ := routerReq(t, m, nil, http.MethodGet, "/ui/mod/game/plates/queue/9", "")
		if code != http.StatusOK {
			t.Fatalf("idle queue plate = %d, want 200", code)
		}
		if strings.Contains(body, `id="queue-plate"`) {
			t.Error("idle queue plate must render no graphic")
		}
	})

	t.Run("an unusable offset renders the error page", func(t *testing.T) {
		for _, target := range []string{"/ui/mod/game/plates/queue/0", "/ui/mod/game/plates/queue/soon"} {
			code, body, _ := routerReq(t, m, nil, http.MethodGet, target, "")
			if code != http.StatusOK {
				t.Fatalf("%s = %d, want 200", target, code)
			}
			if !strings.Contains(body, "queue offset must be 1 or greater") {
				t.Errorf("%s did not name the problem: %s", target, body)
			}
		}
	})
}

func TestQueuePlateData(t *testing.T) {
	m, _, _ := queueFixture(t)

	code, body, hdr := routerReq(t, m, nil, http.MethodGet, "/ui/mod/game/plates/queue/2/data", "")
	if code != http.StatusOK {
		t.Fatalf("queue plate data = %d, want 200: %s", code, body)
	}
	if ct := hdr.Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}
	var data queuePlateData
	if err := json.Unmarshal([]byte(body), &data); err != nil {
		t.Fatalf("decode queue plate data: %v", err)
	}
	if !data.Current || data.Phase != "seeding" || data.Offset != 2 || data.Round != 3 || data.Match != 7 {
		t.Errorf("data = %+v, want current seeding round 3 match 7 offset 2", data)
	}
	if data.Label != "IN QUEUE 2 BACK" {
		t.Errorf("label = %q, want IN QUEUE 2 BACK", data.Label)
	}
	if len(data.Fields) != 2 || data.Fields[0].Field != "Arena" {
		t.Fatalf("fields = %+v, want Arena first of two", data.Fields)
	}
	segments := data.Fields[0].Segments
	if len(segments) != 2 || segments[0].Color != "f4a2a2" || segments[0].Position != "Red" {
		t.Fatalf("first field segments = %+v, want a Red segment on f4a2a2", segments)
	}
	if segments[0].Team == nil || segments[0].Team.Name == "" || segments[0].Team.Number == 0 {
		t.Errorf("first segment carries no team: %+v", segments[0])
	}

	t.Run("nothing past the end reports current false", func(t *testing.T) {
		code, body, _ := routerReq(t, m, nil, http.MethodGet, "/ui/mod/game/plates/queue/9/data", "")
		if code != http.StatusOK {
			t.Fatalf("idle queue plate data = %d, want 200", code)
		}
		var idle queuePlateData
		if err := json.Unmarshal([]byte(body), &idle); err != nil {
			t.Fatalf("decode idle queue plate data: %v", err)
		}
		if idle.Current || idle.Match != 0 || idle.Offset != 9 || len(idle.Fields) != 0 {
			t.Errorf("idle data = %+v, want current false at offset 9 with no fields", idle)
		}
	})

	t.Run("the plate follows the clock", func(t *testing.T) {
		phase, err := m.activePhase(context.Background())
		if err != nil || phase == nil {
			t.Fatalf("active phase: %v", err)
		}
		setClockPointer(t, m, 7, phase.ID)

		code, body, _ := routerReq(t, m, nil, http.MethodGet, "/ui/mod/game/plates/queue/1/data", "")
		if code != http.StatusOK {
			t.Fatalf("repointed queue plate data = %d, want 200", code)
		}
		var moved queuePlateData
		if err := json.Unmarshal([]byte(body), &moved); err != nil {
			t.Fatalf("decode repointed queue plate data: %v", err)
		}
		if moved.Match != 7 {
			t.Errorf("data named match %d, want 7 after the pointer moved", moved.Match)
		}
	})
}

func TestQueuePlateOffset(t *testing.T) {
	for _, tc := range []struct {
		raw    string
		want   int
		reject bool
	}{
		{raw: "1", want: 1},
		{raw: "12", want: 12},
		{raw: "0", reject: true},
		{raw: "-3", reject: true},
		{raw: "", reject: true},
		{raw: "soon", reject: true},
	} {
		got, err := queuePlateOffset(tc.raw)
		if tc.reject {
			if err == nil {
				t.Errorf("queuePlateOffset(%q) = %d, want rejection", tc.raw, got)
			}
			continue
		}
		if err != nil || got != tc.want {
			t.Errorf("queuePlateOffset(%q) = %d, %v, want %d", tc.raw, got, err, tc.want)
		}
	}
}

// queueIndexSection returns the Queue Plates part of the plates index,
// which runs from its heading to the next section.
func queueIndexSection(t *testing.T, body string) string {
	t.Helper()

	start := strings.Index(body, "Queue Plates")
	if start < 0 {
		t.Fatal("plates index missing the Queue Plates section")
	}
	end := strings.Index(body[start:], "Field Plates")
	if end < 0 {
		t.Fatal("Queue Plates section is not followed by Field Plates")
	}
	return body[start : start+end]
}

// sectionNamesMatch reports whether the queue section carries cells for
// the given match numbers.
func sectionNamesMatch(section string, matches ...int) bool {
	for _, match := range matches {
		cell := regexp.MustCompile(fmt.Sprintf(`>\s*%d\s*<`, match))
		if !cell.MatchString(section) {
			return false
		}
	}
	return true
}

func TestPlatesIndexQueueSection(t *testing.T) {
	m, _, phase := queueFixture(t)

	code, body, _ := routerReq(t, m, nil, http.MethodGet, "/ui/mod/game/plates", "")
	if code != http.StatusOK {
		t.Fatalf("plates index = %d, want 200: %s", code, body)
	}
	section := queueIndexSection(t, body)
	for _, want := range []string{
		"/ui/mod/game/plates/queue/1",
		"/ui/mod/game/plates/queue/2",
		"/ui/mod/game/plates/queue/3",
	} {
		if !strings.Contains(section, want) {
			t.Errorf("queue plates section missing %q", want)
		}
	}
	// The three offsets name matches 6, 7 and 8 of the active phase.
	if !sectionNamesMatch(section, 6, 7, 8) {
		t.Errorf("queue plates section does not name matches 6, 7 and 8: %s", section)
	}

	t.Run("offsets past the end show a dash", func(t *testing.T) {
		if err := m.db.Model(&MatchPlacement{}).
			Where("phase_id = ?", phase.ID).
			Update("state", MatchStateComplete).Error; err != nil {
			t.Fatalf("complete the phase: %v", err)
		}
		code, body, _ := routerReq(t, m, nil, http.MethodGet, "/ui/mod/game/plates", "")
		if code != http.StatusOK {
			t.Fatalf("idle plates index = %d, want 200", code)
		}
		section := queueIndexSection(t, body)
		if sectionNamesMatch(section, 6, 7, 8) {
			t.Errorf("idle queue plates section still names a match: %s", section)
		}
		if got := strings.Count(section, "&mdash;"); got != 3 {
			t.Errorf("idle queue plates section has %d dashes, want 3", got)
		}
	})
}
