package schedgen

import (
	"fmt"
	"sort"
)

// divResult holds a per-division sub-config and its generated schedule.
type divResult struct {
	config   DivisionConfig
	schedule *Schedule
}

// GenerateDivisionSchedule generates independent schedules per division
// and interleaves them round-by-round. Divisions are pinned to specific
// fields so teams stay on the same fields across matches.
func GenerateDivisionSchedule(generator string, cfg Config, divisions []DivisionConfig) (*Schedule, error) {
	if len(divisions) == 0 {
		return nil, fmt.Errorf("no divisions configured")
	}

	// Auto-assign fields to divisions that don't have explicit pinning.
	fieldMap := assignFieldsToDivisions(divisions, cfg.Fields, cfg.Positions)

	// Generate a schedule for each division independently.
	results := make([]divResult, 0, len(divisions))

	for _, div := range divisions {
		fields := fieldMap[div.ID]
		rounds := div.Rounds
		if rounds == 0 {
			rounds = cfg.Rounds
		}

		subCfg := Config{
			Fields:    len(fields),
			Positions: cfg.Positions,
			Teams:     len(div.TeamIndices),
			Rounds:    rounds,
			// A pinned width applies to every division; zero lets
			// each division resolve its own from its team count.
			ActivePositions: cfg.ActivePositions,
		}

		sched, err := GenerateSchedule(generator, subCfg)
		if err != nil {
			return nil, fmt.Errorf("division %d: %w", div.ID, err)
		}
		if err := sched.Validate(); err != nil {
			return nil, fmt.Errorf("division %d validation: %w", div.ID, err)
		}

		results = append(results, divResult{config: div, schedule: sched})
	}

	// Interleave all division schedules round-by-round.
	result := interleave(results, fieldMap, cfg)

	// Surface the narrowest active width across divisions; a
	// division that degraded makes the merged schedule report the
	// first reason it encountered.
	result.ActivePositions = cfg.ActiveWidth()
	for _, r := range results {
		if r.schedule.ActivePositions > 0 && r.schedule.ActivePositions < result.ActivePositions {
			result.ActivePositions = r.schedule.ActivePositions
		}
		if r.schedule.WidthDegraded && result.WidthReason == "" {
			result.WidthDegraded = true
			result.WidthReason = r.schedule.WidthReason
		}
	}
	return result, nil
}

// assignFieldsToDivisions assigns fields to divisions that don't have
// explicit pinning. Divisions with explicit Fields keep those; the rest
// get a round-robin assignment of the remaining fields.
func assignFieldsToDivisions(divisions []DivisionConfig, totalFields int, positions int) map[int][]int {
	used := make(map[int]struct{})
	result := make(map[int][]int)

	// First pass: honor explicit pinning.
	for _, div := range divisions {
		if len(div.Fields) > 0 {
			result[div.ID] = make([]int, len(div.Fields))
			copy(result[div.ID], div.Fields)
			for _, f := range div.Fields {
				used[f] = struct{}{}
			}
		}
	}

	// Collect unused fields.
	unused := make([]int, 0, totalFields)
	for f := 0; f < totalFields; f++ {
		if _, ok := used[f]; !ok {
			unused = append(unused, f)
		}
	}

	// Pre-calculate how many fields each auto-assigned division needs, so
	// we can distribute evenly across all divisions.
	type autoDiv struct {
		idx  int
		need int
	}
	autoDivs := make([]autoDiv, 0)
	for i, div := range divisions {
		if len(div.Fields) > 0 {
			continue
		}
		teamCount := len(div.TeamIndices)
		need := (teamCount + positions - 1) / positions
		if need < 1 {
			need = 1
		}
		autoDivs = append(autoDivs, autoDiv{idx: i, need: need})
	}

	// Assign any remaining unused fields round-robin across divisions
	// that still need them.
	for len(unused) > 0 {
		distributed := false
		for _, ad := range autoDivs {
			if len(result[divisions[ad.idx].ID]) >= ad.need {
				continue // Already has enough
			}
			if len(unused) == 0 {
				break
			}
			result[divisions[ad.idx].ID] = append(result[divisions[ad.idx].ID], unused[0])
			unused = unused[1:]
			distributed = true
		}
		if !distributed {
			break
		}
	}

	// When fields are scarce (eg fewer fields than divisions), auto-assigned
	// divisions that received nothing get all fields. Divisions share fields
	// but their matches stay separate — the interleave step handles the
	// time-sharing.
	for _, ad := range autoDivs {
		divID := divisions[ad.idx].ID
		if len(result[divID]) > 0 {
			continue
		}
		allFields := make([]int, totalFields)
		for f := 0; f < totalFields; f++ {
			allFields[f] = f
		}
		result[divID] = allFields
	}

	return result
}

// packBlockGroup is one packing block's membership as resolved from the
// division configs.
type packBlockGroup struct {
	groupID     int
	groupName   string
	order       int
	breakBefore int
	results     []divResult
}

// partitionPackingBlocks groups division results by packing group and
// orders the blocks by (PackOrder, PackGroupID). Divisions with no group
// (PackGroupID 0) form the implicit default block, which carries no
// order or break and sorts first among equal orders, so an event with no
// packing configured keeps exactly the schedule it produced before
// packing existed.
func partitionPackingBlocks(results []divResult) []packBlockGroup {
	byGroup := make(map[int]*packBlockGroup)
	for _, r := range results {
		gid := r.config.PackGroupID
		blk, ok := byGroup[gid]
		if !ok {
			blk = &packBlockGroup{
				groupID:     gid,
				groupName:   r.config.PackName,
				order:       r.config.PackOrder,
				breakBefore: r.config.PackBreak,
			}
			byGroup[gid] = blk
		}
		blk.results = append(blk.results, r)
	}
	// The implicit block has no stored row that could carry an order
	// or a break, so anything the caller set on those fields is
	// ignored.
	if ungrouped, ok := byGroup[0]; ok {
		ungrouped.order = 0
		ungrouped.breakBefore = 0
		ungrouped.groupName = ""
	}

	blocks := make([]packBlockGroup, 0, len(byGroup))
	for _, blk := range byGroup {
		blocks = append(blocks, *blk)
	}
	sort.Slice(blocks, func(i, j int) bool {
		if blocks[i].order != blocks[j].order {
			return blocks[i].order < blocks[j].order
		}
		return blocks[i].groupID < blocks[j].groupID
	})
	return blocks
}

// blockRun is one resolved packing block: its grouping, the rounds its
// divisions interleave into, and how many waves those rounds hold.
type blockRun struct {
	blk    packBlockGroup
	rounds []Round
	waves  int
}

// numberBlockWaves hands out the final one-based match numbers for each
// block's waves, index-aligned with runs and in each block's play order.
// Blocks layout (weave false) gives each block one contiguous run after
// the previous, its break reserved ahead of it. A weave deals the waves
// round-robin across the blocks in order, skipping blocks whose waves
// are spent, so an exhausted pack leaves the rotation and the remaining
// packs' waves continue back to back rather than padding the alternation
// with idle numbers. Both layouts give every wave exactly one number and
// never share one across blocks.
func numberBlockWaves(runs []blockRun, weave bool) [][]int {
	numbered := make([][]int, len(runs))
	if !weave {
		// Match numbers consumed by earlier blocks, breaks
		// included, so later blocks' numbering leaves the gaps
		// in place.
		consumed := 0
		for i, run := range runs {
			first := consumed + run.blk.breakBefore + 1
			numbered[i] = make([]int, run.waves)
			for j := range numbered[i] {
				numbered[i][j] = first + j
			}
			consumed = first + run.waves - 1
		}
		return numbered
	}

	remaining := make([]int, len(runs))
	for i, run := range runs {
		remaining[i] = run.waves
	}
	number := 0
	for {
		dealt := false
		for i := range runs {
			if remaining[i] == 0 {
				continue
			}
			numbered[i] = append(numbered[i], number+1)
			number++
			remaining[i]--
			dealt = true
		}
		if !dealt {
			return numbered
		}
	}
}

// interleave merges division schedules block-by-block. Local field
// indices are remapped to global pinned field indices, and each match is
// tagged with its DivisionID. Matches are greedily compacted when they
// use non-overlapping fields, unless NoCompact is set.
//
// Packing groups partition the day: divisions sharing a PackGroupID are
// packed as one block, and the blocks are numbered in (PackOrder,
// PackGroupID) order so matches never merge across a block boundary.
// How the blocks occupy the day's match numbers depends on the config's
// PackLayout: blocks (the default) give each block a contiguous run with
// its PackBreak reserved ahead of it; a weave deals the blocks' waves
// round-robin instead (see numberBlockWaves). When no division is
// packed, the output is identical to the single-block behavior that
// predates packing.
func interleave(results []divResult, fieldMap map[int][]int, globalCfg Config) *Schedule {
	// Total teams across all divisions.
	totalTeams := 0
	for _, r := range results {
		totalTeams += len(r.config.TeamIndices)
	}

	blocks := partitionPackingBlocks(results)

	// Resolve each block's rounds and wave count first: both layouts
	// emit exactly these waves in this order and differ only in the
	// match numbers they hand out.
	var runs []blockRun
	for _, blk := range blocks {
		rounds := interleaveRounds(blk.results, fieldMap)

		waves := 0
		for _, rd := range rounds {
			waves += len(rd.Matches)
		}
		if waves == 0 {
			// A block with no matches cannot be pointed at on a
			// board, so its break has nothing to separate either.
			continue
		}
		runs = append(runs, blockRun{blk: blk, rounds: rounds, waves: waves})
	}
	numbered := numberBlockWaves(runs, globalCfg.PackLayout == PackLayoutWeave)

	var allRounds []Round
	var packBlocks []PackBlock
	for i, run := range runs {
		divisionIDs := make([]int, 0, len(run.blk.results))
		for _, r := range run.blk.results {
			divisionIDs = append(divisionIDs, r.config.ID)
		}
		sort.Ints(divisionIDs)

		allRounds = append(allRounds, run.rounds...)
		breakBefore := run.blk.breakBefore
		if globalCfg.PackLayout == PackLayoutWeave {
			// A pause "before a block" has no meaning once the
			// block's waves are scattered through the day, so the
			// weave reports no break rather than one it did not
			// take.
			breakBefore = 0
		}
		nums := numbered[i]
		packBlocks = append(packBlocks, PackBlock{
			GroupID:     run.blk.groupID,
			GroupName:   run.blk.groupName,
			DivisionIDs: divisionIDs,
			FirstMatch:  nums[0],
			LastMatch:   nums[len(nums)-1],
			Waves:       nums,
			BreakBefore: breakBefore,
			Rounds:      len(run.rounds),
		})
	}

	teamFields := make(map[int][]int)
	for _, r := range results {
		for _, team := range r.config.TeamIndices {
			teamFields[team] = fieldMap[r.config.ID]
		}
	}

	interleaved := &Schedule{
		TeamFields: teamFields,
		Config: Config{
			Fields:     globalCfg.Fields,
			Positions:  globalCfg.Positions,
			Teams:      totalTeams,
			Rounds:     len(allRounds),
			PackLayout: globalCfg.PackLayout,
		},
		Rounds:        allRounds,
		RoundsDynamic: false,
		Interleaved:   true,
	}

	// A lone default block is the legacy pre-packing behavior, so
	// PackBlocks stays empty and callers can tell "packing not
	// involved" from "packing happened to agree". A run that had real
	// groups still reports even when empty members left only one
	// block standing.
	grouped := len(blocks) > 1 || (len(packBlocks) > 0 && packBlocks[0].GroupID != 0)
	if len(packBlocks) > 0 && grouped {
		// Report what the same divisions cost packed flat,
		// because blocking a legal merge can lengthen the day and
		// the operator should see that cost.
		ungroupedWaves := 0
		for _, rd := range interleaveRounds(results, fieldMap) {
			ungroupedWaves += len(rd.Matches)
		}
		for i := range packBlocks {
			packBlocks[i].UngroupedWaves = ungroupedWaves
		}
		interleaved.PackBlocks = packBlocks
	}

	return interleaved
}

// interleaveRounds runs the per-round collect, flatten, and first-fit
// packing for one set of divisions and returns the rounds it produced.
func interleaveRounds(results []divResult, fieldMap map[int][]int) []Round {
	// Find max rounds across all divisions.
	maxRounds := 0
	for _, r := range results {
		if len(r.schedule.Rounds) > maxRounds {
			maxRounds = len(r.schedule.Rounds)
		}
	}

	// Build a lookup for NoCompact flags.
	noCompact := make(map[int]bool)
	for _, r := range results {
		if r.config.NoCompact {
			noCompact[r.config.ID] = true
		}
	}

	rounds := make([]Round, maxRounds)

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
		// slotFields tracks which fields are used in each compacted match.
		slotFields := make([]map[int]bool, 0)
		// slotSeats tracks the exact (field, position) seats used in
		// each compacted match, so divisions playing at different
		// active widths never collide on one seat.
		slotSeats := make([]map[Location]bool, 0)
		// slotDiv tracks the division of the first match placed in each slot
		// (used for NoCompact checks).
		slotDiv := make([]int, 0)

		for _, m := range allMatches {
			// Collect fields used by this match. Divisions may play
			// at different active widths, so track exact
			// (field, position) seats too: merging two matches that
			// share a seat would silently drop a placement.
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

				// If either side is NoCompact, they must be from the
				// same division to merge.
				if (mNoCompact || sNoCompact) && m.DivisionID != slotDiv[si] {
					continue
				}

				// Check for field conflicts.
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

				// Merge: add placements to existing match.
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

		// Track team appearances in the interleaved round.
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
