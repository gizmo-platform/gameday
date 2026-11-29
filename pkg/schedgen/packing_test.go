package schedgen

import (
	"fmt"
	"sort"
	"strings"
	"testing"
)

// interleaveLegacyRounds is a verbatim copy of the pre-packing per-round
// merge loop from interleave. The golden test below pins the ungrouped
// output of the block-aware interleave to this code, which is the
// byte-identical bar the packing feature promised: with no packing
// configured, nothing about the schedule may change.
func interleaveLegacyRounds(results []divResult, fieldMap map[int][]int) []Round {
	maxRounds := 0
	for _, r := range results {
		if len(r.schedule.Rounds) > maxRounds {
			maxRounds = len(r.schedule.Rounds)
		}
	}

	rounds := make([]Round, maxRounds)

	// Build a lookup for NoCompact flags.
	noCompact := make(map[int]bool)
	for _, r := range results {
		if r.config.NoCompact {
			noCompact[r.config.ID] = true
		}
	}

	for round := 0; round < maxRounds; round++ {
		teamAppearances := make(map[int]int)

		// Collect remapped matches per division for this round.
		type divMatches struct {
			matches []Match
			teamIdx []int
		}
		roundDivs := make([]divMatches, 0, len(results))

		for _, r := range results {
			if round >= len(r.schedule.Rounds) {
				continue // This division has fewer rounds; fields stay idle.
			}

			divRound := r.schedule.Rounds[round]
			fields := fieldMap[r.config.ID]
			teamIdx := r.config.TeamIndices

			divMs := divMatches{teamIdx: teamIdx}
			for _, m := range divRound.Matches {
				remapped := Match{
					Placements: make(map[Location]int),
					DivisionID: r.config.ID,
				}

				for loc, localTeam := range m.Placements {
					// Remap local field index to global pinned field index.
					if loc.Field < len(fields) {
						remapped.Placements[Location{
							Field:    fields[loc.Field],
							Position: loc.Position,
						}] = teamIdx[localTeam]
					}
				}

				divMs.matches = append(divMs.matches, remapped)
			}
			roundDivs = append(roundDivs, divMs)
		}

		// Flatten all matches into a single list for compaction.
		var allMatches []Match
		for _, div := range roundDivs {
			allMatches = append(allMatches, div.matches...)
		}

		// Greedy bin-packing: try to compact matches that don't conflict
		// on fields, respecting NoCompact constraints.
		var compacted []Match
		slotFields := make([]map[int]bool, 0)
		slotSeats := make([]map[Location]bool, 0)
		slotDiv := make([]int, 0)

		for _, m := range allMatches {
			fields := make(map[int]bool)
			seats := make(map[Location]bool)
			for loc := range m.Placements {
				fields[loc.Field] = true
				seats[loc] = true
			}

			placed := false
			mNoCompact := noCompact[m.DivisionID]

			for si := range compacted {
				sNoCompact := noCompact[slotDiv[si]]

				if (mNoCompact || sNoCompact) && m.DivisionID != slotDiv[si] {
					continue
				}

				conflict := false
				for f := range fields {
					if slotFields[si][f] {
						conflict = true
						break
					}
				}
				if !conflict {
					for loc := range seats {
						if slotSeats[si][loc] {
							conflict = true
							break
						}
					}
				}
				if conflict {
					continue
				}

				for loc, team := range m.Placements {
					compacted[si].Placements[loc] = team
					slotFields[si][loc.Field] = true
					slotSeats[si][loc] = true
				}
				placed = true
				break
			}

			if !placed {
				slotFields = append(slotFields, fields)
				slotSeats = append(slotSeats, seats)
				slotDiv = append(slotDiv, m.DivisionID)
				compacted = append(compacted, m)
			}
		}

		for mi, m := range compacted {
			for _, team := range m.Placements {
				teamAppearances[team] = mi
			}
		}

		rounds[round] = Round{
			Matches:         compacted,
			TeamAppearances: teamAppearances,
		}
	}

	return rounds
}

// dumpRounds serializes rounds deterministically for golden comparison.
func dumpRounds(rounds []Round) string {
	var sb strings.Builder
	for ri, rd := range rounds {
		fmt.Fprintf(&sb, "R%d\n", ri)
		for _, m := range rd.Matches {
			locs := make([]Location, 0, len(m.Placements))
			for loc := range m.Placements {
				locs = append(locs, loc)
			}
			sort.Slice(locs, func(i, j int) bool {
				if locs[i].Field != locs[j].Field {
					return locs[i].Field < locs[j].Field
				}
				return locs[i].Position < locs[j].Position
			})
			fmt.Fprintf(&sb, " M div=%d\n", m.DivisionID)
			for _, loc := range locs {
				fmt.Fprintf(&sb, "  %d-%d=t%d\n", loc.Field, loc.Position, m.Placements[loc])
			}
		}
	}
	return sb.String()
}

// buildPackResults runs the GenerateDivisionSchedule preamble (field
// assignment plus per-division generation) so tests can exercise
// interleave directly against both the legacy and block-aware merges.
func buildPackResults(t *testing.T, cfg Config, divisions []DivisionConfig) ([]divResult, map[int][]int) {
	t.Helper()
	fieldMap := assignFieldsToDivisions(divisions, cfg.Fields, cfg.Positions)
	results := make([]divResult, 0, len(divisions))
	for _, div := range divisions {
		fields := fieldMap[div.ID]
		rounds := div.Rounds
		if rounds == 0 {
			rounds = cfg.Rounds
		}
		subCfg := Config{
			Fields:          len(fields),
			Positions:       cfg.Positions,
			Teams:           len(div.TeamIndices),
			Rounds:          rounds,
			ActivePositions: cfg.ActivePositions,
		}
		sched, err := GenerateSchedule("RandomSeeding", subCfg)
		if err != nil {
			t.Fatalf("generate division %d: %v", div.ID, err)
		}
		if err := sched.Validate(); err != nil {
			t.Fatalf("validate division %d: %v", div.ID, err)
		}
		results = append(results, divResult{config: div, schedule: sched})
	}
	return results, fieldMap
}

func TestInterleave_UngroupedGolden(t *testing.T) {
	shapes := []struct {
		name      string
		cfg       Config
		divisions []DivisionConfig
	}{
		{
			name: "two_divisions_shared_fields",
			cfg:  Config{Fields: 2, Positions: 2, Teams: 8, Rounds: 3},
			divisions: []DivisionConfig{
				{ID: 0, TeamIndices: []int{0, 1, 2, 3}},
				{ID: 1, TeamIndices: []int{4, 5, 6, 7}},
			},
		},
		{
			name: "three_divisions_pinned_fields",
			cfg:  Config{Fields: 3, Positions: 4, Teams: 12, Rounds: 2},
			divisions: []DivisionConfig{
				{ID: 0, Fields: []int{0}, TeamIndices: []int{0, 1, 2, 3}},
				{ID: 1, Fields: []int{1}, TeamIndices: []int{4, 5, 6, 7}},
				{ID: 2, Fields: []int{2}, TeamIndices: []int{8, 9, 10, 11}},
			},
		},
		{
			name: "no_compact_mixed",
			cfg:  Config{Fields: 2, Positions: 4, Teams: 8, Rounds: 2},
			divisions: []DivisionConfig{
				{ID: 0, Fields: []int{0}, TeamIndices: []int{0, 1, 2, 3}, NoCompact: true},
				{ID: 1, Fields: []int{1}, TeamIndices: []int{4, 5, 6, 7}},
			},
		},
		{
			name: "uneven_rounds",
			cfg:  Config{Fields: 2, Positions: 2, Teams: 8, Rounds: 4},
			divisions: []DivisionConfig{
				{ID: 0, TeamIndices: []int{0, 1, 2, 3}, Rounds: 2},
				{ID: 1, TeamIndices: []int{4, 5, 6, 7}, Rounds: 4},
			},
		},
	}

	for _, shape := range shapes {
		t.Run(shape.name, func(t *testing.T) {
			results, fieldMap := buildPackResults(t, shape.cfg, shape.divisions)

			want := dumpRounds(interleaveLegacyRounds(results, fieldMap))
			got := interleave(results, fieldMap, shape.cfg)

			if dump := dumpRounds(got.Rounds); dump != want {
				t.Errorf("ungrouped interleave changed shape:\nlegacy:\n%s\nnew:\n%s", want, dump)
			}
			if len(got.PackBlocks) != 0 {
				t.Errorf("ungrouped schedule carries %d pack blocks, want none", len(got.PackBlocks))
			}
			if got.Config.Rounds != len(got.Rounds) {
				t.Errorf("Config.Rounds = %d, want %d", got.Config.Rounds, len(got.Rounds))
			}
		})
	}
}

// handDivision builds a deterministic one-field-per-division division
// schedule: each round holds a single match with one placement per team
// at position 0..n on local field 0.
func handDivision(id int, teams []int, fields []int, nRounds int, mut func(*DivisionConfig)) divResult {
	div := DivisionConfig{ID: id, Fields: fields, TeamIndices: teams}
	if mut != nil {
		mut(&div)
	}
	sched := &Schedule{}
	for r := 0; r < nRounds; r++ {
		m := Match{Placements: make(map[Location]int), DivisionID: id}
		// Sub-schedules carry local team indices; the interleave step
		// remaps them through TeamIndices to global team numbers.
		for pi := range teams {
			m.Placements[Location{Field: 0, Position: pi}] = pi
		}
		sched.Rounds = append(sched.Rounds, Round{Matches: []Match{m}})
	}
	return divResult{config: div, schedule: sched}
}

func TestInterleave_GroupedBlocksContiguous(t *testing.T) {
	// Two divisions on non-overlapping fields would compact into one
	// wave per round when free; grouped apart they must become two
	// sequential blocks of one wave each.
	results := []divResult{
		handDivision(0, []int{0, 1, 2, 3}, []int{0}, 1, func(d *DivisionConfig) {
			d.PackGroupID = 1
			d.PackOrder = 0
			d.PackName = "League"
		}),
		handDivision(1, []int{4, 5, 6, 7}, []int{1}, 1, func(d *DivisionConfig) {
			d.PackGroupID = 2
			d.PackOrder = 1
			d.PackName = "Open"
		}),
	}
	fieldMap := map[int][]int{0: {0}, 1: {1}}

	sched := interleave(results, fieldMap, Config{Fields: 2, Positions: 4, Teams: 8, Rounds: 1})

	if len(sched.Rounds) != 2 {
		t.Fatalf("rounds = %d, want 2 (blocks must not share a round)", len(sched.Rounds))
	}
	if len(sched.PackBlocks) != 2 {
		t.Fatalf("pack blocks = %d, want 2", len(sched.PackBlocks))
	}
	b0, b1 := sched.PackBlocks[0], sched.PackBlocks[1]
	if b0.GroupID != 1 || b0.GroupName != "League" || b0.FirstMatch != 1 || b0.LastMatch != 1 {
		t.Errorf("block 0 = %+v, want League matches 1-1", b0)
	}
	if b1.GroupID != 2 || b1.GroupName != "Open" || b1.FirstMatch != 2 || b1.LastMatch != 2 {
		t.Errorf("block 1 = %+v, want Open matches 2-2", b1)
	}
	if b0.UngroupedWaves != 1 || b1.UngroupedWaves != 1 {
		t.Errorf("ungrouped waves = %d/%d, want 1/1 (free packing fits one wave)",
			b0.UngroupedWaves, b1.UngroupedWaves)
	}
	for ri, rd := range sched.Rounds {
		if len(rd.Matches) != 1 {
			t.Fatalf("round %d has %d matches, want 1", ri, len(rd.Matches))
		}
		if len(rd.Matches[0].Placements) != 4 {
			t.Errorf("round %d match has %d placements, want 4 (no cross-group merge)",
				ri, len(rd.Matches[0].Placements))
		}
	}
}

func TestInterleave_GroupsNeverMergeAcrossBoundary(t *testing.T) {
	// Both divisions pinned to the SAME field but in different groups:
	// the boundary must serialize them, never merge or overlap.
	results := []divResult{
		handDivision(0, []int{0, 1, 2, 3}, []int{0}, 1, func(d *DivisionConfig) {
			d.PackGroupID = 1
			d.PackName = "A"
		}),
		handDivision(1, []int{4, 5, 6, 7}, []int{0}, 1, func(d *DivisionConfig) {
			d.PackGroupID = 2
			d.PackOrder = 1
			d.PackName = "B"
		}),
	}
	fieldMap := map[int][]int{0: {0}, 1: {0}}

	sched := interleave(results, fieldMap, Config{Fields: 1, Positions: 4, Teams: 8, Rounds: 1})

	if len(sched.Rounds) != 2 {
		t.Fatalf("rounds = %d, want 2", len(sched.Rounds))
	}
	for ri, rd := range sched.Rounds {
		divSeen := make(map[int]bool)
		for _, m := range rd.Matches {
			for _, team := range m.Placements {
				if team < 4 {
					divSeen[0] = true
				} else {
					divSeen[1] = true
				}
			}
		}
		if divSeen[0] && divSeen[1] {
			t.Errorf("round %d mixes both groups, violating the block boundary", ri)
		}
	}
	if sched.PackBlocks[0].FirstMatch != 1 || sched.PackBlocks[1].FirstMatch != 2 {
		t.Errorf("blocks = %+v, want contiguous numbering 1 and 2", sched.PackBlocks)
	}
}

func TestInterleave_BreakBeforeConsumesMatchNumbers(t *testing.T) {
	results := []divResult{
		handDivision(0, []int{0, 1, 2, 3}, []int{0}, 1, func(d *DivisionConfig) {
			d.PackGroupID = 1
			d.PackName = "League"
		}),
		handDivision(1, []int{4, 5, 6, 7}, []int{1}, 1, func(d *DivisionConfig) {
			d.PackGroupID = 2
			d.PackOrder = 1
			d.PackBreak = 1
			d.PackName = "Open"
		}),
	}
	fieldMap := map[int][]int{0: {0}, 1: {1}}

	sched := interleave(results, fieldMap, Config{Fields: 2, Positions: 4, Teams: 8, Rounds: 1})

	b0, b1 := sched.PackBlocks[0], sched.PackBlocks[1]
	if b0.FirstMatch != 1 || b0.LastMatch != 1 {
		t.Errorf("block 0 numbering = %d-%d, want 1-1", b0.FirstMatch, b0.LastMatch)
	}
	if b1.FirstMatch != 3 || b1.LastMatch != 3 {
		t.Errorf("block 1 numbering = %d-%d, want 3-3 (match 2 is the break)", b1.FirstMatch, b1.LastMatch)
	}
	if b1.BreakBefore != 1 {
		t.Errorf("block 1 BreakBefore = %d, want 1", b1.BreakBefore)
	}

	// The break must create no rows: two waves total, and no round or
	// match carries the skipped number's division mix.
	waves := 0
	for _, rd := range sched.Rounds {
		waves += len(rd.Matches)
	}
	if waves != 2 {
		t.Errorf("played waves = %d, want 2 (the break is a numbering gap, not a row)", waves)
	}
}

func TestInterleave_GroupOrderIndependentOfInputOrder(t *testing.T) {
	// Group 3 has PackOrder 0 and group 5 PackOrder 1; input order puts
	// group 5 first, so the emitted blocks prove ordering beats input.
	results := []divResult{
		handDivision(1, []int{4, 5, 6, 7}, []int{1}, 1, func(d *DivisionConfig) {
			d.PackGroupID = 5
			d.PackOrder = 1
			d.PackName = "Late"
		}),
		handDivision(0, []int{0, 1, 2, 3}, []int{0}, 1, func(d *DivisionConfig) {
			d.PackGroupID = 3
			d.PackOrder = 0
			d.PackName = "Early"
		}),
	}
	fieldMap := map[int][]int{0: {0}, 1: {1}}

	sched := interleave(results, fieldMap, Config{Fields: 2, Positions: 4, Teams: 8, Rounds: 1})

	if len(sched.PackBlocks) != 2 {
		t.Fatalf("blocks = %d, want 2", len(sched.PackBlocks))
	}
	if sched.PackBlocks[0].GroupID != 3 || sched.PackBlocks[0].GroupName != "Early" {
		t.Errorf("first block = %+v, want group 3 (Early)", sched.PackBlocks[0])
	}
	if sched.PackBlocks[1].GroupID != 5 || sched.PackBlocks[1].GroupName != "Late" {
		t.Errorf("second block = %+v, want group 5 (Late)", sched.PackBlocks[1])
	}
	// Round 0 must hold the Early division's teams.
	for _, m := range sched.Rounds[0].Matches {
		for _, team := range m.Placements {
			if team >= 4 {
				t.Errorf("team %d (late group) appears in round 0", team)
			}
		}
	}
}

func TestInterleave_NoCompactInsideGroup(t *testing.T) {
	// NoCompact must keep working inside a block: both divisions share
	// one block, but their matches still never merge.
	results := []divResult{
		handDivision(0, []int{0, 1, 2, 3}, []int{0}, 1, func(d *DivisionConfig) {
			d.PackGroupID = 1
			d.PackName = "G"
		}),
		handDivision(1, []int{4, 5, 6, 7}, []int{1}, 1, func(d *DivisionConfig) {
			d.PackGroupID = 1
			d.PackName = "G"
			d.NoCompact = true
		}),
	}
	fieldMap := map[int][]int{0: {0}, 1: {1}}

	sched := interleave(results, fieldMap, Config{Fields: 2, Positions: 4, Teams: 8, Rounds: 1})

	if len(sched.PackBlocks) != 1 {
		t.Fatalf("blocks = %d, want 1 (single group)", len(sched.PackBlocks))
	}
	if len(sched.Rounds) != 1 || len(sched.Rounds[0].Matches) != 2 {
		t.Fatalf("rounds/matches = %d, want 1 round with 2 separate matches", len(sched.Rounds))
	}
}

func TestInterleave_GroupMemberWithNoMatches(t *testing.T) {
	// A division whose schedule is empty contributes nothing: its
	// block disappears and its break is not consumed.
	results := []divResult{
		handDivision(0, []int{0, 1, 2, 3}, []int{0}, 1, func(d *DivisionConfig) {
			d.PackGroupID = 1
			d.PackName = "Real"
		}),
		handDivision(1, []int{4}, []int{1}, 0, func(d *DivisionConfig) {
			d.PackGroupID = 2
			d.PackOrder = 1
			d.PackBreak = 1
			d.PackName = "Empty"
		}),
	}
	fieldMap := map[int][]int{0: {0}, 1: {1}}

	sched := interleave(results, fieldMap, Config{Fields: 2, Positions: 4, Teams: 5, Rounds: 1})

	if len(sched.PackBlocks) != 1 {
		t.Fatalf("blocks = %+v, want only the non-empty block", sched.PackBlocks)
	}
	if sched.PackBlocks[0].LastMatch != 1 {
		t.Errorf("block = %+v, want match numbering to end at 1 (no trailing break)", sched.PackBlocks[0])
	}
	if len(sched.Rounds) != 1 {
		t.Errorf("rounds = %d, want 1", len(sched.Rounds))
	}
}

func TestInterleave_MixedGroupedAndUngrouped(t *testing.T) {
	// An ungrouped division forms the implicit default block and plays
	// before grouped blocks, with dense numbering (its block can never
	// carry a break).
	results := []divResult{
		handDivision(0, []int{0, 1, 2, 3}, []int{0}, 1, nil),
		handDivision(1, []int{4, 5, 6, 7}, []int{1}, 1, func(d *DivisionConfig) {
			d.PackGroupID = 7
			d.PackOrder = 1
			d.PackName = "Grouped"
		}),
	}
	fieldMap := map[int][]int{0: {0}, 1: {1}}

	sched := interleave(results, fieldMap, Config{Fields: 2, Positions: 4, Teams: 8, Rounds: 1})

	if len(sched.PackBlocks) != 2 {
		t.Fatalf("blocks = %+v, want implicit block plus the group", sched.PackBlocks)
	}
	if sched.PackBlocks[0].GroupID != 0 {
		t.Errorf("first block group = %d, want 0 (implicit default block)", sched.PackBlocks[0].GroupID)
	}
	if sched.PackBlocks[1].GroupID != 7 || sched.PackBlocks[1].FirstMatch != 2 {
		t.Errorf("second block = %+v, want group 7 starting at match 2", sched.PackBlocks[1])
	}
}

func TestInterleave_MixedWidthsInsideGroupKeepSeatsUnique(t *testing.T) {
	// Two divisions of one group using different numbers of positions
	// on adjacent fields: they may merge, but every seat must stay
	// unique and no placement may be dropped.
	divA := handDivision(0, []int{0, 1}, []int{0}, 1, func(d *DivisionConfig) {
		d.PackGroupID = 1
	})
	divB := handDivision(1, []int{2, 3, 4}, []int{1}, 1, func(d *DivisionConfig) {
		d.PackGroupID = 1
	})
	results := []divResult{divA, divB}
	fieldMap := map[int][]int{0: {0}, 1: {1}}

	sched := interleave(results, fieldMap, Config{Fields: 2, Positions: 4, Teams: 5, Rounds: 1})

	if len(sched.Rounds) != 1 {
		t.Fatalf("rounds = %d, want 1", len(sched.Rounds))
	}
	seen := make(map[Location]bool)
	total := 0
	for _, m := range sched.Rounds[0].Matches {
		for loc := range m.Placements {
			if seen[loc] {
				t.Errorf("seat %s used twice", loc)
			}
			seen[loc] = true
			total++
		}
	}
	if total != 5 {
		t.Errorf("placements = %d, want 5 (none dropped)", total)
	}
}
