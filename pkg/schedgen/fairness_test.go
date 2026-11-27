package schedgen

import (
	"strings"
	"testing"
)

// handSchedule builds a schedule from wave rows: each row lists the
// teams filling one wave in field-major, position-minor order, with -1
// for an empty seat. Rows are grouped into Config.Rounds rounds in
// order.
func handSchedule(c Config, waves [][]int) *Schedule {
	perRound := len(waves) / c.Rounds
	rounds := make([]Round, 0, c.Rounds)
	for r := 0; r < c.Rounds; r++ {
		round := Round{}
		for w := 0; w < perRound; w++ {
			m := Match{Placements: make(map[Location]int)}
			for seat, team := range waves[r*perRound+w] {
				if team < 0 {
					continue
				}
				m.Placements[Location{
					Field:    seat / c.ActiveWidth(),
					Position: seat % c.ActiveWidth(),
				}] = team
			}
			round.Matches = append(round.Matches, m)
		}
		rounds = append(rounds, round)
	}
	return &Schedule{Config: c, Rounds: rounds, ClosestReplay: 99}
}

func TestScoreConsecutiveSlots(t *testing.T) {
	c := Config{Teams: 4, Fields: 2, Positions: 1, Rounds: 2}

	// Teams 2 and 3 play the last wave of round 0 and the first wave
	// of round 1, so each of them plays match 2 immediately after
	// match 1.
	backToBack := handSchedule(c, [][]int{
		{0, 1},
		{2, 3},
		{2, 3},
		{0, 1},
	})
	backToBack.Score()
	if backToBack.ConsecutiveSlots != 2 {
		t.Errorf("ConsecutiveSlots = %d, want 2", backToBack.ConsecutiveSlots)
	}
	if backToBack.ClosestReplay != 1 {
		t.Errorf("ClosestReplay = %d, want 1", backToBack.ClosestReplay)
	}
	// Every team spends both of its matches on one field.
	if backToBack.WorstFieldSpread != 2 {
		t.Errorf("WorstFieldSpread = %d, want 2", backToBack.WorstFieldSpread)
	}

	// The same shape with each team on both fields and no team moving
	// up a wave: no consecutive slots and a perfect field split.
	even := handSchedule(c, [][]int{
		{0, 1},
		{2, 3},
		{1, 0},
		{3, 2},
	})
	even.Score()
	if even.ConsecutiveSlots != 0 {
		t.Errorf("ConsecutiveSlots = %d, want 0", even.ConsecutiveSlots)
	}
	if even.WorstFieldSpread != 0 {
		t.Errorf("WorstFieldSpread = %d, want 0", even.WorstFieldSpread)
	}
}

// TestScoreConsecutiveSlotsIgnoresSingleWave rounds count every team
// as playing the next slot, which is the shape of a one-wave event
// rather than a scheduling defect, so the metric stays silent there.
func TestScoreConsecutiveSlotsIgnoresSingleWave(t *testing.T) {
	c := Config{Teams: 4, Fields: 2, Positions: 2, Rounds: 2}
	s := handSchedule(c, [][]int{
		{0, 1, 2, 3},
		{1, 0, 3, 2},
	})
	s.Score()
	if s.ConsecutiveSlots != 0 {
		t.Errorf("ConsecutiveSlots = %d on a one-wave event, want 0", s.ConsecutiveSlots)
	}
	if s.ClosestReplay != 1 {
		t.Errorf("ClosestReplay = %d, want 1", s.ClosestReplay)
	}
}

func TestScoreFieldSpreadIgnoresSingleFieldEvents(t *testing.T) {
	c := Config{Teams: 4, Fields: 1, Positions: 2, Rounds: 2}
	s := handSchedule(c, [][]int{
		{0, 1},
		{2, 3},
		{0, 1},
		{2, 3},
	})
	s.Score()
	if s.WorstFieldSpread != 0 {
		t.Errorf("WorstFieldSpread = %d on a one-field event, want 0", s.WorstFieldSpread)
	}
}

// TestAnnealGapFloor tracks the shape arithmetic behind the
// back-to-back floor: a round with fewer than minMatchGap+1 waves
// cannot keep every team off consecutive slots without pinning each
// team to one field forever, so the floor is dropped there.
func TestAnnealGapFloor(t *testing.T) {
	for name, tc := range map[string]struct {
		c    Config
		want int
	}{
		"two waves cannot avoid back-to-backs": {Config{Teams: 8, Fields: 2, Positions: 2, Rounds: 4}, 0},
		"three waves can":                      {Config{Teams: 12, Fields: 2, Positions: 2, Rounds: 4}, minMatchGap},
		"one wave has no gap to speak of":      {Config{Teams: 4, Fields: 2, Positions: 2, Rounds: 4}, 0},
	} {
		a := newAnnealer(tc.c, AnnealOptions{Seed: 1}, 1)
		if got := a.gapFloor(); got != tc.want {
			t.Errorf("%s: gapFloor() = %d, want %d (waves %d)", name, got, tc.want, a.waves)
		}
	}
}

// TestAnnealFairnessFloors is the regression test for the complaint
// that schedules left teams playing back-to-back and stranded on one
// field. The shape has three waves a round, so both fairness floors
// are enforced and both are achievable.
func TestAnnealFairnessFloors(t *testing.T) {
	c := Config{Teams: 12, Fields: 2, Positions: 2, Rounds: 4}
	s, err := AnnealSchedule(c, AnnealOptions{Iterations: 20_000, Seed: 0x5EED})
	if err != nil {
		t.Fatal(err)
	}
	s.Score()
	if s.ConsecutiveSlots != 0 {
		t.Errorf("ConsecutiveSlots = %d, want 0", s.ConsecutiveSlots)
	}
	// Twelve teams over four rounds is three matches each, so the
	// closest a schedule can get on two fields is 2/1; that is a
	// spread of one.
	if s.WorstFieldSpread > 1 {
		t.Errorf("WorstFieldSpread = %d, want at most 1", s.WorstFieldSpread)
	}
}

// TestAnnealOneFieldNoBackToBack covers the single-field case, where
// field balance is meaningless but the pit-time floor is not.
func TestAnnealOneFieldNoBackToBack(t *testing.T) {
	c := Config{Teams: 9, Fields: 1, Positions: 4, Rounds: 6}
	s, err := AnnealSchedule(c, AnnealOptions{Iterations: 200_000, Seed: 0x5EED})
	if err != nil {
		t.Fatal(err)
	}
	s.Score()
	if s.ConsecutiveSlots != 0 {
		t.Errorf("ConsecutiveSlots = %d, want 0", s.ConsecutiveSlots)
	}
	if s.WorstFieldSpread != 0 {
		t.Errorf("WorstFieldSpread = %d on a one-field event, want 0", s.WorstFieldSpread)
	}
}

// TestBakedRecordsFairness checks that an artifact carries the
// fairness it delivers, that the header survives a marshal/parse
// round trip, and that an artifact baked before these terms existed
// still parses.
func TestBakedRecordsFairness(t *testing.T) {
	c := Config{Teams: 12, Fields: 2, Positions: 2, Rounds: 3}
	b, err := BakeSchedule(c, AnnealOptions{Iterations: 20_000, Seed: 0x5EED})
	if err != nil {
		t.Fatal(err)
	}

	data, err := b.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "consecutive_slots:") ||
		!strings.Contains(string(data), "worst_field_spread:") {
		t.Errorf("artifact header is missing the fairness metrics:\n%s", data)
	}

	parsed, err := ParseBaked(data)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.ConsecutiveSlots != b.ConsecutiveSlots || parsed.WorstFieldSpread != b.WorstFieldSpread {
		t.Errorf("round trip changed fairness: got %d/%d, want %d/%d",
			parsed.ConsecutiveSlots, parsed.WorstFieldSpread,
			b.ConsecutiveSlots, b.WorstFieldSpread)
	}

	live, err := b.Materialize(c, b.Seed)
	if err != nil {
		t.Fatal(err)
	}
	live.Score()
	if live.ConsecutiveSlots != b.ConsecutiveSlots || live.WorstFieldSpread != b.WorstFieldSpread {
		t.Errorf("materialized schedule %d/%d disagrees with the header %d/%d",
			live.ConsecutiveSlots, live.WorstFieldSpread,
			b.ConsecutiveSlots, b.WorstFieldSpread)
	}
}

func TestParseBakedWithoutFairnessHeader(t *testing.T) {
	// Artifacts baked before the fairness terms existed carry neither
	// key; they must still parse, reporting zero for both.
	legacy := `teams: 4
fields: 2
positions: 1
rounds: 2
cost: 1234
grid:
  - [0, 1, 2, 3]
  - [1, 0, 3, 2]
`
	b, err := ParseBaked([]byte(legacy))
	if err != nil {
		t.Fatal(err)
	}
	if b.ConsecutiveSlots != 0 || b.WorstFieldSpread != 0 {
		t.Errorf("legacy artifact fairness = %d/%d, want 0/0",
			b.ConsecutiveSlots, b.WorstFieldSpread)
	}
}
