package schedgen

import "testing"

// TestFieldSpreadIgnoresFieldsADivisionCannotUse: divisions pinned to
// separate fields never leave their field, which is not unfairness.  The
// spread used to be measured against every field the schedule touched, so
// each team reported its full match count (the round count).
func TestFieldSpreadIgnoresFieldsADivisionCannotUse(t *testing.T) {
	sched, err := GenerateDivisionSchedule("RandomSeeding", Config{
		Fields:    2,
		Positions: 2,
		Teams:     8,
		Rounds:    6,
	}, []DivisionConfig{
		{ID: 1, Fields: []int{0}, TeamIndices: []int{0, 1, 2, 3}},
		{ID: 2, Fields: []int{1}, TeamIndices: []int{4, 5, 6, 7}},
	})
	if err != nil {
		t.Fatal(err)
	}
	sched.Score()
	if sched.WorstFieldSpread != 0 {
		t.Errorf("pinned divisions: WorstFieldSpread = %d, want 0", sched.WorstFieldSpread)
	}
}

// TestFieldSpreadStillFlagsCampingOnSharedFields: a team that had two
// fields and used only one is still reported.
func TestFieldSpreadStillFlagsCampingOnSharedFields(t *testing.T) {
	m := func(field, team int) Match {
		return Match{Placements: map[Location]int{{Field: field, Position: 0}: team}}
	}
	s := &Schedule{
		Config: Config{Fields: 2, Positions: 1, Teams: 2, Rounds: 3},
		Rounds: []Round{
			{Matches: []Match{m(0, 0), m(1, 1)}},
			{Matches: []Match{m(0, 0), m(1, 1)}},
			{Matches: []Match{m(0, 0), m(1, 1)}},
		},
	}
	s.Score()
	if s.WorstFieldSpread != 3 {
		t.Errorf("unpinned: WorstFieldSpread = %d, want 3", s.WorstFieldSpread)
	}
	// The same schedule where each team's division only had its own field.
	s.TeamFields = map[int][]int{0: {0}, 1: {1}}
	s.Score()
	if s.WorstFieldSpread != 0 {
		t.Errorf("with TeamFields: WorstFieldSpread = %d, want 0", s.WorstFieldSpread)
	}
}
