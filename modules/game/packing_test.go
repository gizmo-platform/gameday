package game

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"testing"

	"gorm.io/gorm"

	"github.com/gizmo-platform/gameday/modules/team"
	"github.com/gizmo-platform/gameday/pkg/db"
	"github.com/gizmo-platform/gameday/pkg/schedgen"
)

// packingTeam makes the team shape buildDivisionConfigs reads: a division
// association carrying the name and the NoCompact veto, which is what the
// schedule pages get from ListTeams.
func packingTeam(number int, division team.Division) team.Team {
	return team.Team{
		Number:     number,
		DivisionID: division.ID,
		Division:   division,
	}
}

// TestBuildDivisionConfigsThreadsPacking covers the threading of a
// packing plan into the division configs a division-aware phase hands the
// interleaver: pins become field indices, group identity travels with
// each member, ungrouped divisions carry none of it, and the configs come
// out in block order rather than map order.
func TestBuildDivisionConfigsThreadsPacking(t *testing.T) {
	alpha := team.Division{ID: 1, Name: "Alpha"}
	beta := team.Division{ID: 2, Name: "Beta"}
	gamma := team.Division{ID: 3, Name: "Gamma", NoCompact: true}

	fields := []Field{
		{ID: 10, Name: "Arena", Divisions: []team.Division{alpha, beta}},
		{ID: 11, Name: "Annex", Divisions: []team.Division{gamma}},
	}
	// Gamma first in the team list on purpose: the config order must
	// come from the packing plan, not from the order teams arrived.
	teams := []team.Team{
		packingTeam(301, gamma),
		packingTeam(302, gamma),
		packingTeam(101, alpha),
		packingTeam(102, alpha),
		packingTeam(201, beta),
	}
	packing := map[uint]team.DivisionPacking{
		alpha.ID: {GroupID: 7, GroupName: "Flights", Order: 2},
		beta.ID:  {GroupID: 8, GroupName: "Night", Order: 1, Break: 3},
	}

	configs, warnings := buildDivisionConfigs(fields, teams, packing)
	if len(warnings) != 0 {
		t.Errorf("warnings = %v, want none", warnings)
	}
	if len(configs) != 3 {
		t.Fatalf("configs = %d, want 3", len(configs))
	}

	// The ungrouped division has no plan, which means no order, so it
	// sorts first: an event that packs some divisions and leaves others
	// free runs the free ones before the authored blocks, which is the
	// ordering the interleaver documents and enforces for the implicit
	// block. Beta's group has the lower order, so it precedes Alpha's.
	wantOrder := []int{int(gamma.ID), int(beta.ID), int(alpha.ID)}
	for i, want := range wantOrder {
		if configs[i].ID != want {
			t.Errorf("configs[%d].ID = %d, want %d (order %v)", i, configs[i].ID, want, wantOrder)
		}
	}

	type want struct {
		id      int
		fields  []int
		group   int
		order   int
		brk     int
		name    string
		noComp  bool
		members int
	}
	wants := []want{
		{id: int(beta.ID), fields: []int{0}, group: 8, order: 1, brk: 3, name: "Night", members: 1},
		{id: int(alpha.ID), fields: []int{0}, group: 7, order: 2, name: "Flights", members: 2},
		{id: int(gamma.ID), fields: []int{1}, group: 0, order: 0, brk: 0, name: "", noComp: true, members: 2},
	}
	for _, w := range wants {
		var cfg *schedgen.DivisionConfig
		for i := range configs {
			if configs[i].ID == w.id {
				cfg = &configs[i]
			}
		}
		if cfg == nil {
			t.Fatalf("no config for division %d", w.id)
		}
		if !slices.Equal(cfg.Fields, w.fields) {
			t.Errorf("division %d fields = %v, want %v", w.id, cfg.Fields, w.fields)
		}
		if cfg.PackGroupID != w.group || cfg.PackOrder != w.order || cfg.PackBreak != w.brk || cfg.PackName != w.name {
			t.Errorf("division %d packing = (%d, %d, %d, %q), want (%d, %d, %d, %q)",
				w.id, cfg.PackGroupID, cfg.PackOrder, cfg.PackBreak, cfg.PackName,
				w.group, w.order, w.brk, w.name)
		}
		if cfg.NoCompact != w.noComp {
			t.Errorf("division %d NoCompact = %v, want %v", w.id, cfg.NoCompact, w.noComp)
		}
		if len(cfg.TeamIndices) != w.members {
			t.Errorf("division %d has %d teams, want %d", w.id, len(cfg.TeamIndices), w.members)
		}
	}
}

// TestBuildDivisionConfigsFieldNarrowing covers a member that asked to
// stay on one field: the narrowing applies when the field is both in this
// phase and pinned to the division, and is refused with a warning
// otherwise, because a plan that has gone stale must not take a division
// off a field the operator pinned it to.
func TestBuildDivisionConfigsFieldNarrowing(t *testing.T) {
	alpha := team.Division{ID: 1, Name: "Alpha"}
	beta := team.Division{ID: 2, Name: "Beta"}
	other := team.Division{ID: 3, Name: "Other"}

	// Beta is pinned to the first two fields. The third belongs to a
	// division in no group, so it is a field a plan could name only by
	// going stale: the operator pinned Beta elsewhere, or not at all.
	inPhase := Field{ID: 11, Name: "Annex", Divisions: []team.Division{beta}}
	notPinned := Field{ID: 12, Name: "Overflow", Divisions: []team.Division{other}}
	phaseFields := []Field{
		{ID: 10, Name: "Arena", Divisions: []team.Division{beta}},
		inPhase,
		notPinned,
	}
	phaseTeams := []team.Team{
		packingTeam(401, alpha),
		packingTeam(411, beta),
	}

	tests := []struct {
		name         string
		fieldID      uint
		wantFields   []int
		warningSubst string
		fieldNamed   string
	}{
		{
			name:       "narrowed to a pinned field in the phase",
			fieldID:    inPhase.ID,
			wantFields: []int{1},
		},
		{
			name:         "field not in this phase keeps every pin",
			fieldID:      999,
			wantFields:   []int{0, 1},
			warningSubst: "not in this phase",
		},
		{
			name:         "field not pinned to the division keeps every pin",
			fieldID:      notPinned.ID,
			wantFields:   []int{0, 1},
			warningSubst: "not pinned to it",
			fieldNamed:   "Overflow",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			packing := map[uint]team.DivisionPacking{
				beta.ID: {GroupID: 4, GroupName: "Solo", Order: 1, FieldID: tc.fieldID},
			}

			configs, warnings := buildDivisionConfigs(phaseFields, phaseTeams, packing)
			var cfg *schedgen.DivisionConfig
			for i := range configs {
				if configs[i].ID == int(beta.ID) {
					cfg = &configs[i]
				}
			}
			if cfg == nil {
				t.Fatalf("no config for division %d", beta.ID)
			}
			if !slices.Equal(cfg.Fields, tc.wantFields) {
				t.Errorf("fields = %v, want %v", cfg.Fields, tc.wantFields)
			}
			if tc.warningSubst == "" {
				if len(warnings) != 0 {
					t.Errorf("warnings = %v, want none", warnings)
				}
				return
			}
			if len(warnings) != 1 || !strings.Contains(warnings[0], "Beta") || !strings.Contains(warnings[0], tc.warningSubst) {
				t.Errorf("warnings = %q, want one naming Beta and %q", warnings, tc.warningSubst)
			}
			if tc.fieldNamed != "" && !strings.Contains(warnings[0], tc.fieldNamed) {
				t.Errorf("warning %q does not name %q", warnings[0], tc.fieldNamed)
			}
		})
	}
}

// TestBuildDivisionConfigsWarnsOnSharedFields covers the two members of
// one group whose pins meet on a field: they cannot play at the same
// time, so their block runs one after the other and is longer than the
// member counts suggest. Divisions outside a group, and members on
// disjoint fields, get no lecture.
func TestBuildDivisionConfigsWarnsOnSharedFields(t *testing.T) {
	alpha := team.Division{ID: 1, Name: "Alpha"}
	beta := team.Division{ID: 2, Name: "Beta"}

	tests := []struct {
		name       string
		fields     []Field
		packing    map[uint]team.DivisionPacking
		wantWarnes int
		contains   []string
	}{
		{
			name: "members sharing a field",
			fields: []Field{
				{ID: 10, Name: "Arena", Divisions: []team.Division{alpha, beta}},
			},
			packing: map[uint]team.DivisionPacking{
				alpha.ID: {GroupID: 5, GroupName: "One Flight", Order: 1},
				beta.ID:  {GroupID: 5, GroupName: "One Flight", Order: 1},
			},
			wantWarnes: 1,
			contains:   []string{"Alpha", "Beta", "Arena"},
		},
		{
			name: "members on separate fields",
			fields: []Field{
				{ID: 10, Name: "Arena", Divisions: []team.Division{alpha}},
				{ID: 11, Name: "Annex", Divisions: []team.Division{beta}},
			},
			packing: map[uint]team.DivisionPacking{
				alpha.ID: {GroupID: 5, GroupName: "One Flight", Order: 1},
				beta.ID:  {GroupID: 5, GroupName: "One Flight", Order: 1},
			},
		},
		{
			name: "ungrouped divisions sharing a field",
			fields: []Field{
				{ID: 10, Name: "Arena", Divisions: []team.Division{alpha, beta}},
			},
			packing: nil,
		},
		{
			name: "different groups sharing a field",
			fields: []Field{
				{ID: 10, Name: "Arena", Divisions: []team.Division{alpha, beta}},
			},
			packing: map[uint]team.DivisionPacking{
				alpha.ID: {GroupID: 5, GroupName: "First", Order: 1},
				beta.ID:  {GroupID: 6, GroupName: "Second", Order: 2},
			},
		},
		{
			name: "a member with no pins is auto-assigned and skipped",
			fields: []Field{
				{ID: 10, Name: "Arena", Divisions: []team.Division{alpha}},
			},
			packing: map[uint]team.DivisionPacking{
				alpha.ID: {GroupID: 5, GroupName: "One Flight", Order: 1},
				beta.ID:  {GroupID: 5, GroupName: "One Flight", Order: 1},
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			teams := []team.Team{
				packingTeam(501, alpha),
				packingTeam(511, beta),
			}
			_, warnings := buildDivisionConfigs(tc.fields, teams, tc.packing)
			if len(warnings) != tc.wantWarnes {
				t.Fatalf("warnings = %q, want %d", warnings, tc.wantWarnes)
			}
			for _, want := range tc.contains {
				if !strings.Contains(warnings[0], want) {
					t.Errorf("warning %q does not name %q", warnings[0], want)
				}
			}
		})
	}
}

// packSchedule makes the schedule shape the numbering and summary helpers
// read: waves in play order, plus the blocks they came from.
func packSchedule(wavesPerRound []int, blocks []schedgen.PackBlock, fieldsPerWave [][]int) *schedgen.Schedule {
	s := &schedgen.Schedule{PackBlocks: blocks}
	wave := 0
	for _, matches := range wavesPerRound {
		round := schedgen.Round{}
		for range matches {
			match := schedgen.Match{Placements: map[schedgen.Location]int{}}
			for _, f := range fieldsPerWave[wave] {
				match.Placements[schedgen.Location{Field: f, Position: 0}] = 1
			}
			round.Matches = append(round.Matches, match)
			wave++
		}
		s.Rounds = append(s.Rounds, round)
	}
	return s
}

// TestFlatMatchNumbers covers the one numbering every consumer shares:
// dense from 1 with no blocks, each block's own range with them, and
// trailing waves continuing the last number rather than restarting.
func TestFlatMatchNumbers(t *testing.T) {
	tests := []struct {
		name  string
		sched *schedgen.Schedule
		want  []int
	}{
		{
			name:  "no blocks numbers densely",
			sched: packSchedule([]int{3, 3}, nil, allTwoFields(6)),
			want:  []int{1, 2, 3, 4, 5, 6},
		},
		{
			name: "blocks keep their ranges and skip the break",
			sched: packSchedule([]int{2, 2}, []schedgen.PackBlock{
				{GroupID: 1, FirstMatch: 1, LastMatch: 2},
				{GroupID: 2, FirstMatch: 4, LastMatch: 5, BreakBefore: 1},
			}, allTwoFields(4)),
			want: []int{1, 2, 4, 5},
		},
		{
			name: "waves beyond the blocks continue the count",
			sched: packSchedule([]int{2, 2, 1}, []schedgen.PackBlock{
				{GroupID: 1, FirstMatch: 1, LastMatch: 2},
				{GroupID: 2, FirstMatch: 4, LastMatch: 5, BreakBefore: 1},
			}, allTwoFields(5)),
			want: []int{1, 2, 4, 5, 6},
		},
		{
			name:  "an empty schedule numbers nothing",
			sched: packSchedule(nil, nil, nil),
			want:  []int{},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := flatMatchNumbers(tc.sched)
			if !slices.Equal(got, tc.want) {
				t.Errorf("flatMatchNumbers() = %v, want %v", got, tc.want)
			}
		})
	}
}

// allTwoFields gives every wave one match on field 0, which is enough for
// the helpers, which only read how many waves there are and which fields
// each used.
func allTwoFields(waves int) [][]int {
	out := make([][]int, waves)
	for i := range out {
		out[i] = []int{0}
	}
	return out
}

// TestRoundMatchNumbers checks the chunked view the preview template
// indexes into: the chunks concatenated must be exactly the flat
// numbering, so a wave cannot be shown under two numbers.
func TestRoundMatchNumbers(t *testing.T) {
	s := packSchedule([]int{2, 3, 1}, []schedgen.PackBlock{
		{GroupID: 1, FirstMatch: 1, LastMatch: 2},
		{GroupID: 2, FirstMatch: 4, LastMatch: 7, BreakBefore: 1},
	}, allTwoFields(6))

	chunks := roundMatchNumbers(s)
	if len(chunks) != 3 {
		t.Fatalf("rounds = %d, want 3", len(chunks))
	}
	var flat []int
	for _, c := range chunks {
		flat = append(flat, c...)
	}
	if want := flatMatchNumbers(s); !slices.Equal(flat, want) {
		t.Errorf("chunks concatenated = %v, want %v", flat, want)
	}
	if want := []int{1, 2, 4, 5, 6, 7}; !slices.Equal(flat, want) {
		t.Errorf("flat = %v, want %v", flat, want)
	}
	if len(chunks[1]) != 3 {
		t.Errorf("round 1 has %d numbers, want 3", len(chunks[1]))
	}
}

// TestInsertBreakBands covers the schedule page's band insertion: a gap in
// the numbering becomes one band row at each skipped number, and a
// contiguous run is untouched.
func TestInsertBreakBands(t *testing.T) {
	tests := []struct {
		name     string
		rows     []scheduleRow
		want     []scheduleRow
		bandNums []int
	}{
		{
			name: "no gaps add nothing",
			rows: []scheduleRow{{Round: 1, Match: 1}, {Round: 1, Match: 2}, {Round: 2, Match: 3}},
			want: []scheduleRow{{Round: 1, Match: 1}, {Round: 1, Match: 2}, {Round: 2, Match: 3}},
		},
		{
			name: "one gap adds one band",
			rows: []scheduleRow{{Round: 1, Match: 1}, {Round: 2, Match: 3}},
			want: []scheduleRow{{Round: 1, Match: 1}, {Round: 2, Match: 2, Break: true}, {Round: 2, Match: 3}},
		},
		{
			name: "a longer gap adds one band per number",
			rows: []scheduleRow{{Round: 1, Match: 1}, {Round: 1, Match: 4}},
			want: []scheduleRow{
				{Round: 1, Match: 1},
				{Round: 1, Match: 2, Break: true},
				{Round: 1, Match: 3, Break: true},
				{Round: 1, Match: 4},
			},
		},
		{
			name:     "one row cannot have a gap",
			rows:     []scheduleRow{{Round: 1, Match: 7}},
			want:     []scheduleRow{{Round: 1, Match: 7}},
			bandNums: nil,
		},
		{
			name: "empty input stays empty",
			rows: nil,
			want: nil,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := insertBreakBands(tc.rows)
			if len(got) != len(tc.want) {
				t.Fatalf("rows = %d (%+v), want %d", len(got), got, len(tc.want))
			}
			for i := range got {
				if got[i].Match != tc.want[i].Match || got[i].Round != tc.want[i].Round || got[i].Break != tc.want[i].Break {
					t.Errorf("row %d = %+v, want %+v", i, got[i], tc.want[i])
				}
			}
			for _, row := range got {
				if row.Break && row.Completed {
					t.Errorf("band row %d reports completed, so the display filter would drop it", row.Match)
				}
			}
		})
	}
}

// TestPackBlockSummary covers the preview's block table: group names fall
// back to Default, divisions are named from the teams in the phase, and
// the fields listed are the ones the block's own waves used.
func TestPackBlockSummary(t *testing.T) {
	fields := []Field{{ID: 10, Name: "Arena"}, {ID: 11, Name: "Annex"}}
	names := map[uint]string{1: "Alpha", 2: "Beta"}

	s := packSchedule([]int{1, 1, 1, 1}, []schedgen.PackBlock{
		{GroupID: 1, GroupName: "Flights", DivisionIDs: []int{1}, FirstMatch: 1, LastMatch: 2},
		{GroupID: 2, DivisionIDs: []int{2, 3}, FirstMatch: 4, LastMatch: 5, BreakBefore: 1},
	}, [][]int{{0}, {0}, {1}, {1}})

	rows := packBlockSummary(s, fields, names)
	if len(rows) != 2 {
		t.Fatalf("rows = %d, want 2", len(rows))
	}
	if rows[0].Group != "Flights" {
		t.Errorf("block 0 group = %q, want Flights", rows[0].Group)
	}
	if rows[0].Divisions != "Alpha" || rows[0].Fields != "Arena" {
		t.Errorf("block 0 = divisions %q fields %q, want Alpha / Arena", rows[0].Divisions, rows[0].Fields)
	}
	if rows[0].FirstMatch != 1 || rows[0].LastMatch != 2 || rows[0].Waves != 2 || rows[0].BreakBefore != 0 {
		t.Errorf("block 0 = %d-%d waves %d break %d, want 1-2 waves 2 break 0",
			rows[0].FirstMatch, rows[0].LastMatch, rows[0].Waves, rows[0].BreakBefore)
	}
	if rows[1].Group != "Default" {
		t.Errorf("block 1 group = %q, want Default", rows[1].Group)
	}
	// Division 3 has no team in the phase, so it falls back to its ID.
	if rows[1].Divisions != "Beta, Division 3" {
		t.Errorf("block 1 divisions = %q, want %q", rows[1].Divisions, "Beta, Division 3")
	}
	if rows[1].Fields != "Annex" {
		t.Errorf("block 1 fields = %q, want Annex", rows[1].Fields)
	}
	if rows[1].BreakBefore != 1 {
		t.Errorf("block 1 break = %d, want 1", rows[1].BreakBefore)
	}

	if got := packBlockSummary(packSchedule([]int{1}, nil, [][]int{{0}}), fields, names); got != nil {
		t.Errorf("summary of an ungrouped schedule = %+v, want nil", got)
	}
}

// TestPackCostLine covers the wave-cost line: it stays quiet when the
// blocks cost nothing extra and speaks in both directions otherwise, so
// an operator is not lectured about a plan that came out even.
func TestPackCostLine(t *testing.T) {
	tests := []struct {
		name      string
		blocks    []schedgen.PackBlock
		contains  []string
		wantEmpty bool
	}{
		{
			name:      "no blocks says nothing",
			blocks:    nil,
			wantEmpty: true,
		},
		{
			name: "equal cost says nothing",
			blocks: []schedgen.PackBlock{
				{GroupID: 1, FirstMatch: 1, LastMatch: 3},
				{GroupID: 2, FirstMatch: 4, LastMatch: 6},
			},
			wantEmpty: true,
		},
		{
			name: "a zero ungrouped count says nothing",
			blocks: []schedgen.PackBlock{
				{GroupID: 1, FirstMatch: 1, LastMatch: 3, UngroupedWaves: 0},
			},
			wantEmpty: true,
		},
		{
			name: "a longer day names both counts",
			blocks: []schedgen.PackBlock{
				{GroupID: 1, FirstMatch: 1, LastMatch: 2, UngroupedWaves: 4},
				{GroupID: 2, FirstMatch: 4, LastMatch: 5, BreakBefore: 1, UngroupedWaves: 4},
			},
			contains: []string{"5 waves", "4", "1 fewer"},
		},
		{
			name: "a shorter day says so",
			blocks: []schedgen.PackBlock{
				{GroupID: 1, FirstMatch: 1, LastMatch: 2, UngroupedWaves: 9},
			},
			contains: []string{"2 waves", "9"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			line := packCostLine(&schedgen.Schedule{PackBlocks: tc.blocks})
			if tc.wantEmpty {
				if line != "" {
					t.Errorf("cost line = %q, want empty", line)
				}
				return
			}
			if line == "" {
				t.Fatal("cost line is empty, want one naming both counts")
			}
			for _, want := range tc.contains {
				if !strings.Contains(line, want) {
					t.Errorf("cost line %q does not mention %q", line, want)
				}
			}
		})
	}
}

// TestBracketizationWarnings covers the generation-time reminder that a
// bracketized phase wants one field per division, and that it only
// applies to the roles that bracket.
func TestBracketizationWarnings(t *testing.T) {
	oneField := []Field{{ID: 10, Name: "Arena", Divisions: []team.Division{{ID: 1}}}}
	twoFields := []Field{
		{ID: 10, Name: "Arena", Divisions: []team.Division{{ID: 1}}},
		{ID: 11, Name: "Annex", Divisions: []team.Division{{ID: 1}}},
	}

	if got := bracketizationWarnings(RoleExhibition, twoFields); got != nil {
		t.Errorf("exhibition warnings = %q, want none", got)
	}
	if got := bracketizationWarnings(RoleSeeding, twoFields); got != nil {
		t.Errorf("seeding warnings = %q, want none", got)
	}
	if got := bracketizationWarnings(RoleSemifinal, oneField); got != nil {
		t.Errorf("single-field semifinal warnings = %q, want none", got)
	}

	// Wildcard is registered by the BEST module, so the game module
	// compares it by name; it brackets like the other two.
	for _, role := range []PhaseRole{RoleSemifinal, RoleFinal, PhaseRole("Wildcard")} {
		got := bracketizationWarnings(role, twoFields)
		if len(got) != 1 {
			t.Fatalf("%s warnings = %q, want one", role, got)
		}
		for _, want := range []string{"2 fields", "Arena", "Annex"} {
			if !strings.Contains(got[0], want) {
				t.Errorf("%s warning %q does not mention %q", role, got[0], want)
			}
		}
	}
}

// TestDivisionPackingDegradesToNil covers the read the preview depends on:
// a plan is returned when one exists, and a module with no team module
// asks for none rather than failing generation.
func TestDivisionPackingDegradesToNil(t *testing.T) {
	m, d := newTestModule(t)
	ctx := context.Background()

	if got := m.divisionPacking(ctx); len(got) != 0 {
		t.Errorf("packing on a fresh event = %v, want none", got)
	}

	alpha := seedDivisionTeams(t, d, ensureDivisionRegion(t, d), 600, "Packing Alpha", 1)
	group := team.PackGroup{Name: "Test Flights", Order: 3, BreakBefore: 2}
	if err := d.Create(&group).Error; err != nil {
		t.Fatalf("create pack group: %v", err)
	}
	member := team.PackGroupMember{PackGroupID: group.ID, DivisionID: alpha[0].DivisionID}
	if err := d.Create(&member).Error; err != nil {
		t.Fatalf("create pack group member: %v", err)
	}

	got := m.divisionPacking(ctx)
	pk, ok := got[alpha[0].DivisionID]
	if !ok {
		t.Fatalf("division %d absent from packing plan %v", alpha[0].DivisionID, got)
	}
	if pk.GroupID != group.ID || pk.GroupName != "Test Flights" || pk.Order != 3 || pk.Break != 2 || pk.FieldID != 0 {
		t.Errorf("plan = %+v, want group %d Test Flights order 3 break 2 field 0", pk, group.ID)
	}

	m.tm = nil
	if got := m.divisionPacking(ctx); got != nil {
		t.Errorf("packing without a team module = %v, want nil", got)
	}
}

// seedPinnedField creates a field pinned to the given divisions, the way
// the field form does, so the packing plan's narrowing has pins to check
// against.
func seedPinnedField(t *testing.T, d *db.DB, name string, divisions ...team.Division) Field {
	t.Helper()

	field := Field{Name: name}
	if err := d.Create(&field).Error; err != nil {
		t.Fatalf("create field %s: %v", name, err)
	}
	if len(divisions) == 0 {
		return field
	}
	if err := d.Model(&field).Association("Divisions").Replace(divisions); err != nil {
		t.Fatalf("pin %s: %v", name, err)
	}
	field.Divisions = divisions
	return field
}

// previewPackingSchedule posts a division-aware schedule preview through
// the router and returns the rendered body.
func previewPackingSchedule(t *testing.T, m *Module, phaseID uint, fields []Field, teams []team.Team) string {
	t.Helper()

	form := url.Values{}
	for _, f := range fields {
		form.Add("fields", fmt.Sprintf("%d", f.ID))
	}
	for _, tm := range teams {
		form.Add("selected_teams", fmt.Sprintf("%d", tm.ID))
	}
	form.Set("rounds", "1")
	form.Set("schedule_type", "OneShot")

	code, body, _ := routerReq(t, m, adminContext(), "POST",
		fmt.Sprintf("/ui/mod/game/schedule/phases/%d/select-teams", phaseID), form.Encode())
	if code != 200 {
		t.Fatalf("preview status = %d, want 200 (body %s)", code, body)
	}
	return body
}

// candidateMatchNumbers reads the match numbers the preview wrote, one per
// placement, sorted.
func candidateMatchNumbers(t *testing.T, d *db.DB) []int {
	t.Helper()

	placements, err := gorm.G[MatchPlacement](d.DB).Where(&MatchPlacement{PhaseID: CandidatePhase}).Find(context.Background())
	if err != nil {
		t.Fatalf("load candidate placements: %v", err)
	}
	nums := make([]int, 0, len(placements))
	for _, p := range placements {
		nums = append(nums, p.Match)
	}
	slices.Sort(nums)
	return nums
}

// TestPreviewPackingBlocksNumberWavesAndBreak is the end-to-end shape the
// feature exists for: two divisions on their own fields, packed into two
// blocks with a break between them, so the second block's waves carry
// numbers past the reserved one and the schedule page draws a band over
// the gap. Without the packing groups the same event numbers densely.
func TestPreviewPackingBlocksNumberWavesAndBreak(t *testing.T) {
	tests := []struct {
		name         string
		packing      bool
		wantNums     []int
		wantBlockDoc bool
	}{
		{
			name:         "packed blocks skip the break number",
			packing:      true,
			wantNums:     []int{1, 1, 2, 2, 4, 4, 5, 5},
			wantBlockDoc: true,
		},
		{
			name:         "unpacking merges the divisions densely",
			packing:      false,
			wantNums:     []int{1, 1, 1, 1, 2, 2, 2, 2},
			wantBlockDoc: false,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			m, d := newTestModule(t)
			ctx := context.Background()
			region := ensureDivisionRegion(t, d)

			seedFieldPosition(t, d, "Pack Left")
			seedFieldPosition(t, d, "Pack Right")

			alpha := seedDivisionTeams(t, d, region, 700, "Pack Alpha", 4)[0].Division
			beta := seedDivisionTeams(t, d, region, 710, "Pack Beta", 4)[0].Division
			firstField := seedPinnedField(t, d, "Pack Arena", alpha)
			secondField := seedPinnedField(t, d, "Pack Annex", beta)
			fields := []Field{firstField, secondField}

			if tc.packing {
				first := team.PackGroup{Name: "Pack Flights", Order: 1}
				second := team.PackGroup{Name: "Pack Night", Order: 2, BreakBefore: 1}
				for _, g := range []*team.PackGroup{&first, &second} {
					if err := d.Create(g).Error; err != nil {
						t.Fatalf("create pack group %s: %v", g.Name, err)
					}
				}
				for _, mem := range []team.PackGroupMember{
					{PackGroupID: first.ID, DivisionID: alpha.ID},
					{PackGroupID: second.ID, DivisionID: beta.ID},
				} {
					if err := d.Create(&mem).Error; err != nil {
						t.Fatalf("create pack group member: %v", err)
					}
				}
			}

			phase := createPhase(t, d, GamePhase{
				Name:          "Packed Phase",
				ScheduleType:  "OneShot",
				DivisionAware: true,
			})

			var selected []team.Team
			for _, division := range []team.Division{alpha, beta} {
				teams, err := m.tm.ListTeams(ctx, team.Team{DivisionID: division.ID})
				if err != nil {
					t.Fatalf("list teams for %s: %v", division.Name, err)
				}
				selected = append(selected, teams...)
			}

			body := previewPackingSchedule(t, m, phase.ID, fields, selected)
			if got := candidateMatchNumbers(t, d); !slices.Equal(got, tc.wantNums) {
				t.Errorf("placement match numbers = %v, want %v", got, tc.wantNums)
			}
			if has := strings.Contains(body, "Packing Blocks"); has != tc.wantBlockDoc {
				t.Errorf("preview block summary present = %v, want %v", has, tc.wantBlockDoc)
			}
			if tc.packing {
				for _, want := range []string{"Pack Flights", "Pack Night", "Pack Alpha", "Pack Beta"} {
					if !strings.Contains(body, want) {
						t.Errorf("preview block summary does not name %s", want)
					}
				}
				if !strings.Contains(body, "waves;") {
					t.Error("preview does not carry the wave-cost line")
				}
			}

			code, body, _ := routerReq(t, m, adminContext(), "POST",
				fmt.Sprintf("/ui/mod/game/schedule/phases/%d/accept-schedule", phase.ID), "")
			if code != 303 {
				t.Fatalf("accept status = %d, want 303 (body %s)", code, body)
			}

			code, page, _ := routerReq(t, m, adminContext(), "GET",
				fmt.Sprintf("/ui/mod/game/schedule/phases/%d", phase.ID), "")
			if code != 200 {
				t.Fatalf("schedule page status = %d, want 200 (body %s)", code, page)
			}
			if has := strings.Contains(page, "schedule-break"); has != tc.wantBlockDoc {
				t.Errorf("schedule page break band present = %v, want %v", has, tc.wantBlockDoc)
			}
			if tc.packing {
				if !strings.Contains(page, "no matches at 3") {
					t.Errorf("schedule page band does not name the reserved number:\n%s", page)
				}
				if strings.Contains(page, "<td>3</td>") {
					t.Error("schedule page shows a match row for the reserved number")
				}
			}
		})
	}
}
