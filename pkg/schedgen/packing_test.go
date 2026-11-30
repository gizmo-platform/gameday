package schedgen

import (
	"fmt"
	"slices"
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
	if !slices.Equal(b0.Waves, []int{1}) || !slices.Equal(b1.Waves, []int{3}) {
		t.Errorf("block waves = %v / %v, want [1] / [3]", b0.Waves, b1.Waves)
	}
	if b1.BreakBefore != 1 {
		t.Errorf("block 1 BreakBefore = %d, want 1", b1.BreakBefore)
	}

	// The break is a blocks-layout concept: the same divisions woven
	// take no break, report none, and number densely from 1.
	woven := interleave(results, fieldMap, Config{Fields: 2, Positions: 4, Teams: 8, Rounds: 1, PackLayout: PackLayoutWeave})
	for _, blk := range woven.PackBlocks {
		if blk.BreakBefore != 0 {
			t.Errorf("woven block %d BreakBefore = %d, want 0 (breaks are inert under a weave)", blk.GroupID, blk.BreakBefore)
		}
	}
	if !slices.Equal(woven.PackBlocks[0].Waves, []int{1}) || !slices.Equal(woven.PackBlocks[1].Waves, []int{2}) {
		t.Errorf("woven waves = %v / %v, want [1] / [2]",
			woven.PackBlocks[0].Waves, woven.PackBlocks[1].Waves)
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

// weaveHandResults makes the motivating shape by hand: pack U (teams
// 0-3, field 0) and pack O (teams 4-7, field 1), one wave per round,
// with the given round counts.
func weaveHandResults(uRounds, oRounds int) ([]divResult, map[int][]int) {
	results := []divResult{
		handDivision(0, []int{0, 1, 2, 3}, []int{0}, uRounds, func(d *DivisionConfig) {
			d.PackGroupID = 1
			d.PackOrder = 0
			d.PackName = "U"
		}),
		handDivision(1, []int{4, 5, 6, 7}, []int{1}, oRounds, func(d *DivisionConfig) {
			d.PackGroupID = 2
			d.PackOrder = 1
			d.PackName = "O"
		}),
	}
	return results, map[int][]int{0: {0}, 1: {1}}
}

// expectBlockWaves checks each block's Waves against want, keyed by
// group ID, and that the compatibility range still reads min/max of the
// list.
func expectBlockWaves(t *testing.T, sched *Schedule, want map[int][]int) {
	t.Helper()
	if len(sched.PackBlocks) != len(want) {
		t.Fatalf("blocks = %d, want %d", len(sched.PackBlocks), len(want))
	}
	for _, blk := range sched.PackBlocks {
		w, ok := want[blk.GroupID]
		if !ok {
			t.Errorf("unexpected block %d", blk.GroupID)
			continue
		}
		if !slices.Equal(blk.Waves, w) {
			t.Errorf("block %d waves = %v, want %v", blk.GroupID, blk.Waves, w)
		}
		if blk.FirstMatch != w[0] || blk.LastMatch != w[len(w)-1] {
			t.Errorf("block %d range = %d-%d, want %d-%d",
				blk.GroupID, blk.FirstMatch, blk.LastMatch, w[0], w[len(w)-1])
		}
	}
}

// countWaves is the day's wave total, the number the operator feels.
func countWaves(sched *Schedule) int {
	waves := 0
	for _, rd := range sched.Rounds {
		waves += len(rd.Matches)
	}
	return waves
}

// walkPackPattern labels every wave, in the order the schedule plays
// them, with the group of the pack that owns it. A wave whose
// placements belong to two different packs fails the test: the pack
// partition is the invariant both layouts preserve.
func walkPackPattern(t *testing.T, sched *Schedule, owner func(int) int) []int {
	t.Helper()
	var pattern []int
	for _, rd := range sched.Rounds {
		for _, m := range rd.Matches {
			if len(m.Placements) == 0 {
				t.Fatal("wave with no placements")
			}
			own := -1
			for _, team := range m.Placements {
				if o := owner(team); own == -1 {
					own = o
				} else if o != own {
					t.Fatalf("a wave mixes packs %d and %d", own, o)
				}
			}
			pattern = append(pattern, own)
		}
	}
	return pattern
}

func TestInterleave_WeaveGoldenUngrouped(t *testing.T) {
	shapes := []struct {
		name      string
		cfg       Config
		divisions []DivisionConfig
	}{
		{
			name: "two_divisions_shared_fields",
			cfg:  Config{Fields: 2, Positions: 2, Teams: 8, Rounds: 3, PackLayout: PackLayoutWeave},
			divisions: []DivisionConfig{
				{ID: 0, TeamIndices: []int{0, 1, 2, 3}},
				{ID: 1, TeamIndices: []int{4, 5, 6, 7}},
			},
		},
		{
			name: "three_divisions_pinned_fields",
			cfg:  Config{Fields: 3, Positions: 4, Teams: 12, Rounds: 2, PackLayout: PackLayoutWeave},
			divisions: []DivisionConfig{
				{ID: 0, Fields: []int{0}, TeamIndices: []int{0, 1, 2, 3}},
				{ID: 1, Fields: []int{1}, TeamIndices: []int{4, 5, 6, 7}},
				{ID: 2, Fields: []int{2}, TeamIndices: []int{8, 9, 10, 11}},
			},
		},
		{
			name: "uneven_rounds",
			cfg:  Config{Fields: 2, Positions: 2, Teams: 8, Rounds: 4, PackLayout: PackLayoutWeave},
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
				t.Errorf("weave changed the schedule of an ungrouped event:\nlegacy:\n%s\nweave:\n%s", want, dump)
			}
			if len(got.PackBlocks) != 0 {
				t.Errorf("ungrouped weave carries %d pack blocks, want none", len(got.PackBlocks))
			}
			if got.Config.PackLayout != PackLayoutWeave {
				t.Errorf("merged Config.PackLayout = %q, want weave", got.Config.PackLayout)
			}
		})
	}
}

func TestInterleave_WeaveAlternatesWaves(t *testing.T) {
	results, fieldMap := weaveHandResults(4, 4)

	sched := interleave(results, fieldMap, Config{Fields: 2, Positions: 4, Teams: 8, Rounds: 4, PackLayout: PackLayoutWeave})

	expectBlockWaves(t, sched, map[int][]int{1: {1, 3, 5, 7}, 2: {2, 4, 6, 8}})
	if waves := countWaves(sched); waves != 8 {
		t.Errorf("waves = %d, want 8 (the weave reorders, it does not extend)", waves)
	}
	// The blocks still arrive in authored order, and the numbering
	// alternates U O U O down the day's match numbers.
	if sched.PackBlocks[0].GroupID != 1 || sched.PackBlocks[1].GroupID != 2 {
		t.Errorf("blocks = %+v, want U then O", sched.PackBlocks)
	}
	nums := []int{}
	for _, blk := range sched.PackBlocks {
		nums = append(nums, blk.Waves...)
	}
	if owners := walkPackPattern(t, sched, func(team int) int {
		if team < 4 {
			return 1
		}
		return 2
	}); !slices.Equal(owners, []int{1, 1, 1, 1, 2, 2, 2, 2}) {
		// The rounds themselves stay block-major; only the numbers
		// interleave, which is what makes the alternation.
		t.Errorf("block-major walk = %v, want UUUUOOOO", owners)
	}
	if !slices.Equal(nums, []int{1, 3, 5, 7, 2, 4, 6, 8}) {
		t.Errorf("numbering in play order = %v, want 1,3,5,7,2,4,6,8", nums)
	}
}

func TestInterleave_WeaveUnequalPacksDoNotPad(t *testing.T) {
	results, fieldMap := weaveHandResults(4, 2)

	sched := interleave(results, fieldMap, Config{Fields: 2, Positions: 4, Teams: 8, Rounds: 4, PackLayout: PackLayoutWeave})

	// O leaves the rotation after its second wave and U's remaining
	// waves continue back to back: U O U O U U.
	expectBlockWaves(t, sched, map[int][]int{1: {1, 3, 5, 6}, 2: {2, 4}})
	if waves := countWaves(sched); waves != 6 {
		t.Errorf("waves = %d, want 6 (no idle waves padding the alternation)", waves)
	}
}

func TestInterleave_WeaveOrderSelectsWhoLeads(t *testing.T) {
	results, fieldMap := weaveHandResults(2, 2)
	// Swap the authored order so O leads; nothing else changes.
	results[1].config.PackOrder = -1
	results[0].config.PackOrder = 0

	sched := interleave(results, fieldMap, Config{Fields: 2, Positions: 4, Teams: 8, Rounds: 2, PackLayout: PackLayoutWeave})

	expectBlockWaves(t, sched, map[int][]int{1: {2, 4}, 2: {1, 3}})
	if sched.PackBlocks[0].GroupID != 2 {
		t.Errorf("first block = %d, want O (2) to lead", sched.PackBlocks[0].GroupID)
	}
	for _, m := range sched.Rounds[0].Matches {
		for _, team := range m.Placements {
			if team < 4 {
				t.Errorf("team %d (U) leads the day although O has the lower order", team)
			}
		}
	}
}

func TestInterleave_WeaveNeverMixesAPack(t *testing.T) {
	// The cross-pack merge blocks refuse, weave must also refuse,
	// even when the packs want to share a field: alternation gives
	// every wave to exactly one pack.
	results := []divResult{
		handDivision(0, []int{0, 1, 2, 3}, []int{0}, 2, func(d *DivisionConfig) {
			d.PackGroupID = 1
			d.PackName = "U"
		}),
		handDivision(1, []int{4, 5, 6, 7}, []int{0}, 2, func(d *DivisionConfig) {
			d.PackGroupID = 2
			d.PackOrder = 1
			d.PackName = "O"
		}),
	}
	fieldMap := map[int][]int{0: {0}, 1: {0}}

	sched := interleave(results, fieldMap, Config{Fields: 1, Positions: 4, Teams: 8, Rounds: 2, PackLayout: PackLayoutWeave})

	expectBlockWaves(t, sched, map[int][]int{1: {1, 3}, 2: {2, 4}})
	if waves := countWaves(sched); waves != 4 {
		t.Errorf("waves = %d, want 4", waves)
	}
	owners := walkPackPattern(t, sched, func(team int) int {
		if team < 4 {
			return 1
		}
		return 2
	})
	if !slices.Equal(owners, []int{1, 1, 2, 2}) {
		t.Errorf("owners = %v, want UUOO", owners)
	}
	for _, rd := range sched.Rounds {
		for _, m := range rd.Matches {
			if len(m.Placements) != 4 {
				t.Errorf("wave has %d placements, want 4 (no cross-pack merge)", len(m.Placements))
			}
		}
	}
}

func TestInterleave_WeaveWaveCountEqualsBlocks(t *testing.T) {
	// The cost claim, pinned: same partition, both layouts, identical
	// wave totals — the weave reorders numbers, it never spends
	// extra waves (and blocks spend the break separately).
	results, fieldMap := weaveHandResults(4, 3)
	base := Config{Fields: 2, Positions: 4, Teams: 8, Rounds: 4}

	blocked := interleave(results, fieldMap, base)
	woven := interleave(results, fieldMap, Config{Fields: 2, Positions: 4, Teams: 8, Rounds: 4, PackLayout: PackLayoutWeave})

	if countWaves(woven) != countWaves(blocked) {
		t.Errorf("weave waves = %d, blocks waves = %d, want equal", countWaves(woven), countWaves(blocked))
	}
	if countWaves(woven) != 7 {
		t.Errorf("waves = %d, want 7 (4 + 3)", countWaves(woven))
	}
	expectBlockWaves(t, blocked, map[int][]int{1: {1, 2, 3, 4}, 2: {5, 6, 7}})
	expectBlockWaves(t, woven, map[int][]int{1: {1, 3, 5, 7}, 2: {2, 4, 6}})
}

func TestInterleave_WeaveWavesListIsExact(t *testing.T) {
	// Waves must match the numbers the block's teams actually
	// occupy: walk the waves in play order, number them from the
	// concatenated block lists (the contract every consumer uses),
	// and compare against each block's own report.
	results, fieldMap := weaveHandResults(4, 2)
	owner := func(team int) int {
		if team < 4 {
			return 1
		}
		return 2
	}

	for _, tc := range []struct {
		name string
		cfg  Config
	}{
		{name: "blocks", cfg: Config{Fields: 2, Positions: 4, Teams: 8, Rounds: 4}},
		{name: "weave", cfg: Config{Fields: 2, Positions: 4, Teams: 8, Rounds: 4, PackLayout: PackLayoutWeave}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sched := interleave(results, fieldMap, tc.cfg)

			numbered := map[int]int{}
			i := 0
			for _, blk := range sched.PackBlocks {
				for _, n := range blk.Waves {
					numbered[i] = n
					i++
				}
			}
			owners := walkPackPattern(t, sched, owner)
			if len(owners) != i {
				t.Fatalf("walk waves = %d, numbering covers %d", len(owners), i)
			}

			occupied := map[int][]int{}
			for wave, own := range owners {
				occupied[own] = append(occupied[own], numbered[wave])
			}
			for _, blk := range sched.PackBlocks {
				if !slices.Equal(occupied[blk.GroupID], blk.Waves) {
					t.Errorf("block %d occupies %v, its Waves say %v",
						blk.GroupID, occupied[blk.GroupID], blk.Waves)
				}
			}
		})
	}
}

func TestInterleave_WeaveMixedWidthsKeepSeatsUnique(t *testing.T) {
	// Two packs of different sizes sharing a field under a weave:
	// every wave belongs to one pack, no seat is used twice within a
	// wave, and no placement is dropped.
	results := []divResult{
		handDivision(0, []int{0, 1}, []int{0}, 2, func(d *DivisionConfig) {
			d.PackGroupID = 1
		}),
		handDivision(1, []int{2, 3, 4}, []int{0}, 2, func(d *DivisionConfig) {
			d.PackGroupID = 2
			d.PackOrder = 1
		}),
	}
	fieldMap := map[int][]int{0: {0}, 1: {0}}

	sched := interleave(results, fieldMap, Config{Fields: 1, Positions: 4, Teams: 5, Rounds: 2, PackLayout: PackLayoutWeave})

	expectBlockWaves(t, sched, map[int][]int{1: {1, 3}, 2: {2, 4}})
	total := 0
	for _, rd := range sched.Rounds {
		seen := make(map[Location]bool)
		for _, m := range rd.Matches {
			for loc := range m.Placements {
				if seen[loc] {
					t.Errorf("seat %s used twice in one wave", loc)
				}
				seen[loc] = true
				total++
			}
		}
	}
	if total != 10 {
		t.Errorf("placements = %d, want 10 (2 waves x 2 teams + 2 waves x 3 teams)", total)
	}
}

// TestInterleave_PackBlockRoundsCoverTheWalk pins PackBlock.Rounds: the
// blocks' round counts tile Schedule.Rounds exactly, in PackBlocks
// order, under both layouts, so a consumer can recover each wave's round
// within its own block.
func TestInterleave_PackBlockRoundsCoverTheWalk(t *testing.T) {
	results, fieldMap := weaveHandResults(4, 3)
	for _, layout := range []PackLayout{PackLayoutBlocks, PackLayoutWeave} {
		sched := interleave(results, fieldMap, Config{Fields: 2, Positions: 4, Teams: 8, Rounds: 4, PackLayout: layout})
		if len(sched.PackBlocks) != 2 {
			t.Fatalf("layout %q: %d pack blocks, want 2", layout, len(sched.PackBlocks))
		}
		start := 0
		for _, blk := range sched.PackBlocks {
			if blk.Rounds <= 0 {
				t.Errorf("layout %q: block %d reports %d rounds", layout, blk.GroupID, blk.Rounds)
			}
			waves := 0
			for _, rd := range sched.Rounds[start : start+blk.Rounds] {
				waves += len(rd.Matches)
			}
			if waves != len(blk.Waves) {
				t.Errorf("layout %q: block %d rounds hold %d waves, Waves lists %d", layout, blk.GroupID, waves, len(blk.Waves))
			}
			start += blk.Rounds
		}
		if start != len(sched.Rounds) {
			t.Errorf("layout %q: block rounds sum to %d, schedule has %d", layout, start, len(sched.Rounds))
		}
	}
}

// scoreMatch builds a one-field wave seating the given teams in
// position order.
func scoreMatch(teams ...int) Match {
	m := Match{Placements: map[Location]int{}}
	for i, tm := range teams {
		m.Placements[Location{Field: 0, Position: i}] = tm
	}
	return m
}

// TestScore_MeasuresGapsInPlayOrder pins Score to the schedule's own
// match numbers. Rounds of different widths used to collide under the
// index + roundID*width arithmetic (a negative Closest Replay), and a
// weave's alternation and a block's break were invisible to it.
func TestScore_MeasuresGapsInPlayOrder(t *testing.T) {
	cfg := Config{Fields: 1, Positions: 2, Teams: 8}

	t.Run("ragged rounds", func(t *testing.T) {
		// Team 0 plays the third wave of a three-wave round and then
		// the next wave, which is a genuine back-to-back.
		s := &Schedule{Config: cfg, Interleaved: true, Rounds: []Round{
			{Matches: []Match{scoreMatch(2, 3), scoreMatch(4, 5), scoreMatch(0, 1)}},
			{Matches: []Match{scoreMatch(0, 6)}},
		}}
		s.Score()
		if s.ClosestReplay != 1 {
			t.Errorf("ClosestReplay = %d, want 1", s.ClosestReplay)
		}
		if s.ConsecutiveSlots != 1 {
			t.Errorf("ConsecutiveSlots = %d, want 1", s.ConsecutiveSlots)
		}
	})

	t.Run("weave spaces each pack", func(t *testing.T) {
		// Pack A (teams 0-3) plays 1 and 3, pack B (4-7) plays 2 and
		// 4: the walk is block-major, but nobody plays back to back.
		s := &Schedule{Config: cfg, Interleaved: true,
			Rounds: []Round{
				{Matches: []Match{scoreMatch(0, 1), scoreMatch(0, 2)}},
				{Matches: []Match{scoreMatch(4, 5), scoreMatch(4, 6)}},
			},
			PackBlocks: []PackBlock{
				{GroupID: 1, Waves: []int{1, 3}, Rounds: 1},
				{GroupID: 2, Waves: []int{2, 4}, Rounds: 1},
			}}
		s.Score()
		if s.ClosestReplay != 2 {
			t.Errorf("ClosestReplay = %d, want 2", s.ClosestReplay)
		}
		if s.ConsecutiveSlots != 0 {
			t.Errorf("ConsecutiveSlots = %d, want 0", s.ConsecutiveSlots)
		}
	})

	t.Run("break widens the gap", func(t *testing.T) {
		// Team 0 plays the last wave of block A (2) and the first of
		// block B (4); the reserved 3 sits between them.
		s := &Schedule{Config: cfg, Interleaved: true,
			Rounds: []Round{
				{Matches: []Match{scoreMatch(1, 2), scoreMatch(0, 3)}},
				{Matches: []Match{scoreMatch(0, 4), scoreMatch(5, 6)}},
			},
			PackBlocks: []PackBlock{
				{GroupID: 1, Waves: []int{1, 2}, Rounds: 1},
				{GroupID: 2, Waves: []int{4, 5}, BreakBefore: 1, Rounds: 1},
			}}
		s.Score()
		if s.ClosestReplay != 2 {
			t.Errorf("ClosestReplay = %d, want 2", s.ClosestReplay)
		}
		if s.ConsecutiveSlots != 0 {
			t.Errorf("ConsecutiveSlots = %d, want 0", s.ConsecutiveSlots)
		}
	})
}
