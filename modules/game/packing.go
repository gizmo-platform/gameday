package game

// Packing groups decide which divisions' matches may share a wave and in
// what order the resulting blocks run through the day. The plan itself is
// authored in the team module, next to the divisions it talks about; this
// file is the game module's side of it: reading the plan, folding it into
// the division configs the generator receives, numbering the waves the
// blocks and their breaks produce, and telling the operator what the plan
// cost them.
//
// Field pins stay the authority on which fields a division may use. A
// packing group only orders divisions in time, and its optional per-member
// field narrowing can only pick a field the division is already pinned to.

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/gizmo-platform/gameday/modules/team"
	"github.com/gizmo-platform/gameday/pkg/schedgen"
)

// divisionPacking reads this event's packing plan. Packing is optional
// operator state and having no plan at all is the normal case, so any
// failure (including a database that has not reached the packing tables'
// migration) degrades to "no groups" rather than failing generation.
func (m *Module) divisionPacking(ctx context.Context) map[uint]team.DivisionPacking {
	if m.tm == nil {
		return nil
	}
	packing, err := m.tm.DivisionPacking(ctx)
	if err != nil {
		slog.Debug("Packing plan unavailable, packing divisions freely", "error", err)
		return nil
	}
	return packing
}

// buildDivisionConfigs turns the selected teams and fields into the
// per-division configs the interleaving generator expects, applying the
// packing plan as it goes: group identity and block order for every
// member, and a narrowed field list for a member that asked to stay on
// one field. The returned warnings describe a plan that cannot do what it
// says, so the operator learns why the schedule differs from the plan
// rather than discovering it at the field.
func buildDivisionConfigs(fields []Field, teams []team.Team, packing map[uint]team.DivisionPacking) ([]schedgen.DivisionConfig, []string) {
	// divisionFields maps a division ID to 0-based indices into fields,
	// which is the field language the generator speaks.
	divisionFields := make(map[uint][]int)
	for i, f := range fields {
		for _, div := range f.Divisions {
			divisionFields[div.ID] = append(divisionFields[div.ID], i)
		}
	}

	divisionTeams := make(map[uint][]int)
	divisionNoCompact := make(map[uint]bool)
	names := divisionNames(teams)
	for i, t := range teams {
		if t.DivisionID == 0 {
			continue
		}
		divisionTeams[t.DivisionID] = append(divisionTeams[t.DivisionID], i)
		divisionNoCompact[t.DivisionID] = t.Division.NoCompact
	}

	var warnings []string
	configs := make([]schedgen.DivisionConfig, 0, len(divisionTeams))
	for divID, teamIndices := range divisionTeams {
		cfg := schedgen.DivisionConfig{
			ID:          int(divID),
			Fields:      divisionFields[divID],
			Rounds:      0, // Use global rounds
			TeamIndices: teamIndices,
			NoCompact:   divisionNoCompact[divID],
		}
		if pk, ok := packing[divID]; ok {
			cfg.PackGroupID = int(pk.GroupID)
			cfg.PackOrder = pk.Order
			cfg.PackBreak = pk.Break
			cfg.PackName = pk.GroupName
			if pk.FieldID != 0 {
				cfg.Fields, warnings = narrowDivisionField(fields, divisionFields[divID], pk.FieldID, divisionName(names, divID), cfg.Fields, warnings)
			}
		}
		configs = append(configs, cfg)
	}

	// Group order first, then the division ID as the tie-break it
	// already was, so blocks run in the authored order and a group's
	// divisions still arrive in a stable order.
	sort.Slice(configs, func(i, j int) bool {
		a, b := configs[i], configs[j]
		if a.PackOrder != b.PackOrder {
			return a.PackOrder < b.PackOrder
		}
		if a.PackGroupID != b.PackGroupID {
			return a.PackGroupID < b.PackGroupID
		}
		return a.ID < b.ID
	})

	warnings = append(warnings, groupFieldCollisionWarnings(configs, fields, names)...)
	return configs, warnings
}

// narrowDivisionField replaces a division's field list with the single
// field the packing plan named, which the plan's form already checked
// against the division's pins. A narrowed field that is not in this
// phase, or not pinned to the division, is reported and ignored: keeping
// the pins is the safe reading of a plan that has gone stale.
func narrowDivisionField(fields []Field, pinned []int, fieldID uint, divName string, current []int, warnings []string) ([]int, []string) {
	idx := -1
	for i, f := range fields {
		if f.ID == fieldID {
			idx = i
			break
		}
	}
	if idx < 0 {
		return current, append(warnings, fmt.Sprintf(
			"%s is narrowed to a field that is not in this phase, so it keeps all of its pinned fields.", divName))
	}
	if !slices.Contains(pinned, idx) {
		return current, append(warnings, fmt.Sprintf(
			"%s is narrowed to %s, which is not pinned to it, so it keeps all of its pinned fields.",
			divName, fields[idx].Name))
	}
	return []int{idx}, warnings
}

// groupFieldCollisionWarnings reports two members of one packing group
// whose fields overlap. The pair cannot play at the same time, so they
// serialize inside their own block and the block is longer than its
// member counts suggest. Divisions with no pins are auto-assigned by the
// generator, so their field sets are not known yet and are skipped.
func groupFieldCollisionWarnings(configs []schedgen.DivisionConfig, fields []Field, names map[uint]string) []string {
	type member struct {
		id     uint
		fields []int
	}
	groups := make(map[int][]member)
	for _, cfg := range configs {
		if cfg.PackGroupID == 0 || len(cfg.Fields) == 0 {
			continue
		}
		groups[cfg.PackGroupID] = append(groups[cfg.PackGroupID], member{id: uint(cfg.ID), fields: cfg.Fields})
	}

	var warnings []string
	groupIDs := make([]int, 0, len(groups))
	for gid := range groups {
		groupIDs = append(groupIDs, gid)
	}
	sort.Ints(groupIDs)
	for _, gid := range groupIDs {
		members := groups[gid]
		for i := 0; i < len(members); i++ {
			for j := i + 1; j < len(members); j++ {
				shared := sharedFieldNames(members[i].fields, members[j].fields, fields)
				if len(shared) == 0 {
					continue
				}
				warnings = append(warnings, fmt.Sprintf(
					"%s and %s share %s, so they cannot play at the same time and run one after the other in their block.",
					divisionName(names, members[i].id),
					divisionName(names, members[j].id),
					strings.Join(shared, ", ")))
			}
		}
	}
	return warnings
}

// bracketizationRole reports whether a phase's role means bracketized
// play, where a division should see the same field all the way through.
// Wildcard is registered by the BEST module rather than declared here, so
// it is compared by name to keep the game module independent of BEST.
func bracketizationRole(role PhaseRole) bool {
	return role == RoleSemifinal || role == RoleFinal || role == PhaseRole("Wildcard")
}

// bracketizationWarnings reports a division pinned to more than one field
// in a bracketized phase. Keeping one division on one field is the point
// of bracketizing: a differently-built field then affects only one
// division's teams, and a division that wanders loses that guarantee.
func bracketizationWarnings(role PhaseRole, fields []Field) []string {
	if !bracketizationRole(role) {
		return nil
	}
	divFields := make(map[uint][]string)
	for _, f := range fields {
		for _, div := range f.Divisions {
			divFields[div.ID] = append(divFields[div.ID], f.Name)
		}
	}
	ids := make([]uint, 0, len(divFields))
	for id := range divFields {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })

	var warnings []string
	for _, id := range ids {
		if len(divFields[id]) > 1 {
			warnings = append(warnings, fmt.Sprintf(
				"a division in this bracketized phase is pinned to %d fields (%s); one field per division keeps a differently-built field off the other divisions.",
				len(divFields[id]), strings.Join(divFields[id], ", ")))
		}
	}
	return warnings
}

// packBlockRow is one row of the preview's block summary: what runs in
// this block, on which fields, under which match numbers, and what it
// cost to keep the block apart from the others.
type packBlockRow struct {
	Group        string
	Divisions    string
	Fields       string
	MatchNumbers string
	Waves        int
	BreakBefore  int
}

// blockWaveCount counts the waves a block plays. Waves is the block's
// own record and is authoritative; the FirstMatch..LastMatch range is
// the fallback for blocks built before Waves existed, and clamped
// because under weave the range spans other blocks' numbers.
func blockWaveCount(blk schedgen.PackBlock) int {
	if len(blk.Waves) > 0 {
		return len(blk.Waves)
	}
	waves := blk.LastMatch - blk.FirstMatch + 1
	if waves < 0 {
		return 0
	}
	return waves
}

// matchNumberLabel renders the numbers one block plays. A contiguous
// run (the blocks layout) shows as a range; a woven block's scattered
// numbers show individually. The result carries an HTML entity for the
// range dash and is meant for a |safe template rendering; every number
// in it comes from the schedule, never from operator input.
func matchNumberLabel(blk schedgen.PackBlock) string {
	waves := blk.Waves
	if len(waves) == 0 {
		if blk.LastMatch < blk.FirstMatch {
			return ""
		}
		for n := blk.FirstMatch; n <= blk.LastMatch; n++ {
			waves = append(waves, n)
		}
	}
	if len(waves) == 0 {
		return ""
	}
	if len(waves) == 1 {
		return strconv.Itoa(waves[0])
	}
	contiguous := true
	for i := 1; i < len(waves); i++ {
		if waves[i] != waves[i-1]+1 {
			contiguous = false
			break
		}
	}
	if contiguous {
		return fmt.Sprintf("%d&ndash;%d", waves[0], waves[len(waves)-1])
	}
	labels := make([]string, 0, len(waves))
	for _, n := range waves {
		labels = append(labels, strconv.Itoa(n))
	}
	return strings.Join(labels, ", ")
}

// packBlockSummary describes the schedule's blocks for the preview. The
// blocks were emitted in order, so their waves are a contiguous run of
// the flattened wave sequence and each block's fields are whatever its
// own matches actually used.
func packBlockSummary(s *schedgen.Schedule, fields []Field, names map[uint]string) []packBlockRow {
	if len(s.PackBlocks) == 0 {
		return nil
	}
	// One set of field indices per wave, in the order the schedule
	// plays them.
	waveFields := make([]map[int]bool, 0)
	for _, round := range s.Rounds {
		for _, match := range round.Matches {
			used := make(map[int]bool)
			for loc := range match.Placements {
				used[loc.Field] = true
			}
			waveFields = append(waveFields, used)
		}
	}

	rows := make([]packBlockRow, 0, len(s.PackBlocks))
	next := 0
	for _, blk := range s.PackBlocks {
		waves := blockWaveCount(blk)
		used := make(map[int]bool)
		for i := next; i < next+waves && i < len(waveFields); i++ {
			for f := range waveFields[i] {
				used[f] = true
			}
		}
		next += waves

		divNames := make([]string, 0, len(blk.DivisionIDs))
		for _, id := range blk.DivisionIDs {
			divNames = append(divNames, divisionName(names, uint(id)))
		}
		name := blk.GroupName
		if name == "" {
			name = "Default"
		}
		rows = append(rows, packBlockRow{
			Group:        name,
			Divisions:    strings.Join(divNames, ", "),
			Fields:       fieldNamesIn(used, fields),
			MatchNumbers: matchNumberLabel(blk),
			Waves:        waves,
			BreakBefore:  blk.BreakBefore,
		})
	}
	return rows
}

// packCostLine states the price of the packing plan in waves, the number
// an operator feels. It only speaks when grouping actually cost
// something, so an event whose blocks come out even is not lectured.
func packCostLine(s *schedgen.Schedule) string {
	if len(s.PackBlocks) == 0 {
		return ""
	}
	grouped := 0
	ungrouped := 0
	for _, blk := range s.PackBlocks {
		grouped += blockWaveCount(blk)
		grouped += blk.BreakBefore
		// The generator reports the flat cost on every block, since it
		// is one figure for the whole schedule; read whichever block
		// carries it rather than assuming the first one does.
		if ungrouped == 0 {
			ungrouped = blk.UngroupedWaves
		}
	}
	if ungrouped == 0 || grouped == ungrouped {
		return ""
	}
	if grouped < ungrouped {
		return fmt.Sprintf("Grouped into %d waves; packing every division together would take %d.", grouped, ungrouped)
	}
	return fmt.Sprintf("Grouped into %d waves; packing every division together would take %d, %d fewer.",
		grouped, ungrouped, grouped-ungrouped)
}

// flatMatchNumbers assigns a one-based match number to every wave in the
// schedule, in the order the waves are played. Without packing blocks the
// numbers are dense from 1, which is what a schedule has always had; with
// them each block keeps its own contiguous range, so the reserved break
// numbers stay empty and every consumer numbers its rows the same way.
func flatMatchNumbers(s *schedgen.Schedule) []int {
	total := 0
	for _, round := range s.Rounds {
		total += len(round.Matches)
	}
	nums := make([]int, 0, total)
	if len(s.PackBlocks) == 0 {
		for i := 1; i <= total; i++ {
			nums = append(nums, i)
		}
		return nums
	}
	for _, blk := range s.PackBlocks {
		if len(blk.Waves) > 0 {
			for _, n := range blk.Waves {
				if len(nums) >= total {
					break
				}
				nums = append(nums, n)
			}
			continue
		}
		for n := blk.FirstMatch; n <= blk.LastMatch && len(nums) < total; n++ {
			nums = append(nums, n)
		}
	}
	last := 0
	if len(nums) > 0 {
		last = nums[len(nums)-1]
	}
	for len(nums) < total {
		last++
		nums = append(nums, last)
	}
	return nums
}

// roundMatchNumbers is flatMatchNumbers chunked per round, which is how
// the preview template looks a wave's number up from inside its loops.
func roundMatchNumbers(s *schedgen.Schedule) [][]int {
	flat := flatMatchNumbers(s)
	out := make([][]int, 0, len(s.Rounds))
	start := 0
	for _, round := range s.Rounds {
		end := start + len(round.Matches)
		if end > len(flat) {
			end = len(flat)
		}
		out = append(out, flat[start:end])
		start = end
	}
	return out
}

// divisionNames indexes the divisions the given teams carry by ID, which
// is where a phase's division names come from: the teams in the phase
// carry their own division rows.
func divisionNames(teams []team.Team) map[uint]string {
	names := make(map[uint]string)
	for _, t := range teams {
		if t.DivisionID > 0 && t.Division.Name != "" {
			names[t.DivisionID] = t.Division.Name
		}
	}
	return names
}

// divisionName names a division for operator-facing text, falling back to
// its ID when no team carried the name (a division with no teams in this
// phase has nothing to read it from).
func divisionName(names map[uint]string, id uint) string {
	if n, ok := names[id]; ok && n != "" {
		return n
	}
	return fmt.Sprintf("Division %d", id)
}

// sharedFieldNames names the fields two field-index lists have in common.
func sharedFieldNames(a, b []int, fields []Field) []string {
	set := make(map[int]struct{}, len(b))
	for _, i := range b {
		set[i] = struct{}{}
	}
	shared := []string{}
	for _, i := range a {
		if _, ok := set[i]; ok && i >= 0 && i < len(fields) {
			shared = append(shared, fields[i].Name)
		}
	}
	sort.Strings(shared)
	return shared
}

// fieldNamesIn names a set of field indices in field order.
func fieldNamesIn(used map[int]bool, fields []Field) string {
	names := []string{}
	for i, f := range fields {
		if used[i] {
			names = append(names, f.Name)
		}
	}
	return strings.Join(names, ", ")
}

// packLayoutFromForm reads the pack_layout select from a form. Anything
// that is not "weave" (including an absent field, so every form written
// before weaving existed) keeps the classic end-to-end blocks layout.
func packLayoutFromForm(v string) schedgen.PackLayout {
	if strings.EqualFold(strings.TrimSpace(v), string(schedgen.PackLayoutWeave)) {
		return schedgen.PackLayoutWeave
	}
	return schedgen.PackLayoutBlocks
}

// packLayoutFormValue names a layout for the form round-trip: the value
// the select's options carry.
func packLayoutFormValue(l schedgen.PackLayout) string {
	if l == schedgen.PackLayoutWeave {
		return "weave"
	}
	return "blocks"
}
