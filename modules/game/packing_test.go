package game

import (
	"context"
	"fmt"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strconv"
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
			name: "woven waves follow their own lists",
			sched: packSchedule([]int{2, 2}, []schedgen.PackBlock{
				{GroupID: 1, FirstMatch: 1, LastMatch: 3, Waves: []int{1, 3}},
				{GroupID: 2, FirstMatch: 2, LastMatch: 4, Waves: []int{2, 4}},
			}, allTwoFields(4)),
			want: []int{1, 3, 2, 4},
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

// TestScheduleWaves covers the play-order walk the preview writes and
// renders from: numbers follow flatMatchNumbers, the list comes out in
// play order, and each wave's round restarts at the start of its block.
func TestScheduleWaves(t *testing.T) {
	type got struct{ Number, Round int }
	collect := func(waves []scheduleWave) []got {
		out := make([]got, 0, len(waves))
		for _, w := range waves {
			out = append(out, got{w.Number, w.Round})
		}
		return out
	}

	tests := []struct {
		name  string
		sched *schedgen.Schedule
		want  []got
	}{
		{
			name:  "unpacked keeps the walk's rounds and dense numbers",
			sched: packSchedule([]int{2, 2}, nil, allTwoFields(4)),
			want:  []got{{1, 0}, {2, 0}, {3, 1}, {4, 1}},
		},
		{
			name: "blocks skip the break and restart rounds per block",
			sched: packSchedule([]int{2, 1, 2}, []schedgen.PackBlock{
				{GroupID: 1, FirstMatch: 1, LastMatch: 3, Waves: []int{1, 2, 3}, Rounds: 2},
				{GroupID: 2, FirstMatch: 5, LastMatch: 6, Waves: []int{5, 6}, BreakBefore: 1, Rounds: 1},
			}, allTwoFields(5)),
			want: []got{{1, 0}, {2, 0}, {3, 1}, {5, 0}, {6, 0}},
		},
		{
			name: "weave comes out in play order, alternating blocks",
			sched: packSchedule([]int{2, 2}, []schedgen.PackBlock{
				{GroupID: 1, FirstMatch: 1, LastMatch: 3, Waves: []int{1, 3}, Rounds: 1},
				{GroupID: 2, FirstMatch: 2, LastMatch: 4, Waves: []int{2, 4}, Rounds: 1},
			}, allTwoFields(4)),
			want: []got{{1, 0}, {2, 0}, {3, 0}, {4, 0}},
		},
		{
			name: "blocks without a recorded round count keep the walk index",
			sched: packSchedule([]int{1, 1}, []schedgen.PackBlock{
				{GroupID: 1, FirstMatch: 1, LastMatch: 1},
				{GroupID: 2, FirstMatch: 2, LastMatch: 2},
			}, allTwoFields(2)),
			want: []got{{1, 0}, {2, 1}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if g := collect(scheduleWaves(tt.sched)); !slices.Equal(g, tt.want) {
				t.Errorf("scheduleWaves = %v, want %v", g, tt.want)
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
	if rows[0].MatchNumbers != "1&ndash;2" || rows[0].Waves != 2 || rows[0].BreakBefore != 0 {
		t.Errorf("block 0 = numbers %q waves %d break %d, want 1&ndash;2 waves 2 break 0",
			rows[0].MatchNumbers, rows[0].Waves, rows[0].BreakBefore)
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
	if rows[1].MatchNumbers != "4&ndash;5" || rows[1].Waves != 2 {
		t.Errorf("block 1 = numbers %q waves %d, want 4&ndash;5 waves 2", rows[1].MatchNumbers, rows[1].Waves)
	}
	if rows[1].BreakBefore != 1 {
		t.Errorf("block 1 break = %d, want 1", rows[1].BreakBefore)
	}

	if got := packBlockSummary(packSchedule([]int{1}, nil, [][]int{{0}}), fields, names); got != nil {
		t.Errorf("summary of an ungrouped schedule = %+v, want nil", got)
	}
}

// TestPackBlockSummaryWovenNumbers covers the weave layout: a block's
// Waves are scattered across the day, the row labels them individually,
// and the wave count (and so the walk cursor) comes from Waves, not the
// min..max range, which spans other blocks' numbers.
func TestPackBlockSummaryWovenNumbers(t *testing.T) {
	fields := []Field{{ID: 10, Name: "Arena"}, {ID: 11, Name: "Annex"}}
	names := map[uint]string{1: "Alpha", 2: "Beta"}

	// Two woven blocks of 4 and 3 waves; blocks order keeps the
	// block-major walk (U's waves first, then O's).
	s := packSchedule([]int{1, 1, 1, 1, 1, 1, 1}, []schedgen.PackBlock{
		{GroupID: 1, GroupName: "Upper", DivisionIDs: []int{1}, FirstMatch: 1, LastMatch: 7, Waves: []int{1, 3, 5, 7}},
		{GroupID: 2, GroupName: "Open", DivisionIDs: []int{2}, FirstMatch: 2, LastMatch: 6, Waves: []int{2, 4, 6}},
	}, [][]int{{0}, {0}, {0}, {0}, {1}, {1}, {1}})

	rows := packBlockSummary(s, fields, names)
	if len(rows) != 2 {
		t.Fatalf("rows = %d, want 2", len(rows))
	}
	if rows[0].MatchNumbers != "1, 3, 5, 7" || rows[0].Waves != 4 {
		t.Errorf("Upper = numbers %q waves %d, want \"1, 3, 5, 7\" waves 4", rows[0].MatchNumbers, rows[0].Waves)
	}
	if rows[1].MatchNumbers != "2, 4, 6" || rows[1].Waves != 3 {
		t.Errorf("Open = numbers %q waves %d, want \"2, 4, 6\" waves 3", rows[1].MatchNumbers, rows[1].Waves)
	}
	// The walk cursor advanced by 4, so the second block sees only its
	// own three waves' fields (Annex), not the first block's Arena.
	if rows[1].Fields != "Annex" {
		t.Errorf("Open fields = %q, want Annex", rows[1].Fields)
	}
}

// TestMatchNumberLabel covers the block label directly: ranges for
// contiguous runs, a bare number for a single wave, comma lists for
// woven blocks, and an empty label for a block with nothing to show.
func TestMatchNumberLabel(t *testing.T) {
	tests := []struct {
		name string
		blk  schedgen.PackBlock
		want string
	}{
		{
			name: "contiguous range",
			blk:  schedgen.PackBlock{FirstMatch: 3, LastMatch: 6},
			want: "3&ndash;6",
		},
		{
			name: "single wave bare",
			blk:  schedgen.PackBlock{FirstMatch: 4, LastMatch: 4},
			want: "4",
		},
		{
			name: "woven waves listed",
			blk:  schedgen.PackBlock{FirstMatch: 1, LastMatch: 7, Waves: []int{1, 3, 5, 7}},
			want: "1, 3, 5, 7",
		},
		{
			name: "waves win over range",
			blk:  schedgen.PackBlock{FirstMatch: 1, LastMatch: 2, Waves: []int{2, 4}},
			want: "2, 4",
		},
		{
			name: "waves one wave bare",
			blk:  schedgen.PackBlock{FirstMatch: 5, LastMatch: 9, Waves: []int{5}},
			want: "5",
		},
		{
			name: "inverted range empty",
			blk:  schedgen.PackBlock{FirstMatch: 3, LastMatch: 2},
			want: "",
		},
		{
			name: "zero block bare zero",
			blk:  schedgen.PackBlock{},
			want: "0",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := matchNumberLabel(tc.blk); got != tc.want {
				t.Errorf("matchNumberLabel(%+v) = %q, want %q", tc.blk, got, tc.want)
			}
		})
	}
}

// TestBlockWaveCount covers the wave counter: Waves is authoritative,
// and the range fallback (for blocks without Waves) clamps at zero.
func TestBlockWaveCount(t *testing.T) {
	if got := blockWaveCount(schedgen.PackBlock{FirstMatch: 1, LastMatch: 9, Waves: []int{2, 4}}); got != 2 {
		t.Errorf("with Waves = %d, want 2", got)
	}
	if got := blockWaveCount(schedgen.PackBlock{FirstMatch: 4, LastMatch: 6}); got != 3 {
		t.Errorf("range fallback = %d, want 3", got)
	}
	if got := blockWaveCount(schedgen.PackBlock{FirstMatch: 6, LastMatch: 4}); got != 0 {
		t.Errorf("inverted range = %d, want 0", got)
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
// bracketized phase wants one field per division: it only applies to the
// roles that bracket, names the division, and is settled by a packing plan
// that narrows the division to one of its pinned fields.
func TestBracketizationWarnings(t *testing.T) {
	uil := team.Division{ID: 1, Name: "UIL Large"}
	oneField := []Field{{ID: 10, Name: "Arena", Divisions: []team.Division{uil}}}
	twoFields := []Field{
		{ID: 10, Name: "Arena", Divisions: []team.Division{uil}},
		{ID: 11, Name: "Annex", Divisions: []team.Division{uil}},
	}

	if got := bracketizationWarnings(RoleExhibition, twoFields, nil); got != nil {
		t.Errorf("exhibition warnings = %q, want none", got)
	}
	if got := bracketizationWarnings(RoleSeeding, twoFields, nil); got != nil {
		t.Errorf("seeding warnings = %q, want none", got)
	}
	if got := bracketizationWarnings(RoleSemifinal, oneField, nil); got != nil {
		t.Errorf("single-field semifinal warnings = %q, want none", got)
	}

	// Wildcard is registered by the BEST module, so the game module
	// compares it by name; it brackets like the other two.
	for _, role := range []PhaseRole{RoleSemifinal, RoleFinal, PhaseRole("Wildcard")} {
		got := bracketizationWarnings(role, twoFields, nil)
		if len(got) != 1 {
			t.Fatalf("%s warnings = %q, want one", role, got)
		}
		for _, want := range []string{"UIL Large", "2 fields", "Arena", "Annex"} {
			if !strings.Contains(got[0], want) {
				t.Errorf("%s warning %q does not mention %q", role, got[0], want)
			}
		}
	}

	narrowed := map[uint]team.DivisionPacking{1: {GroupID: 3, GroupName: "UIL", FieldID: 11}}
	if got := bracketizationWarnings(RoleFinal, twoFields, narrowed); got != nil {
		t.Errorf("narrowed-to-one-field warnings = %q, want none", got)
	}

	// A narrowed field that is not one of the division's pins is
	// ignored by generation, so the division still plays on both.
	stale := map[uint]team.DivisionPacking{1: {GroupID: 3, GroupName: "UIL", FieldID: 99}}
	if got := bracketizationWarnings(RoleFinal, twoFields, stale); len(got) != 1 {
		t.Errorf("stale narrowing warnings = %q, want one", got)
	}

	// A group member that is not narrowed keeps every pin.
	grouped := map[uint]team.DivisionPacking{1: {GroupID: 3, GroupName: "UIL"}}
	if got := bracketizationWarnings(RoleFinal, twoFields, grouped); len(got) != 1 {
		t.Errorf("unnarrowed member warnings = %q, want one", got)
	}

	// A division row without a name falls back to its ID.
	unnamed := []Field{
		{ID: 10, Name: "Arena", Divisions: []team.Division{{ID: 7}}},
		{ID: 11, Name: "Annex", Divisions: []team.Division{{ID: 7}}},
	}
	if got := bracketizationWarnings(RoleFinal, unnamed, nil); len(got) != 1 || !strings.Contains(got[0], "Division 7") {
		t.Errorf("unnamed division warnings = %q, want one naming Division 7", got)
	}
}

// TestSplitTeamsWithoutDivision covers which teams a division-aware
// phase leaves out, and that a field with no divisions at all is left
// whole for the flat fallback.
func TestSplitTeamsWithoutDivision(t *testing.T) {
	a := team.Team{ID: 1, Number: 101, Name: "Alpha", DivisionID: 5}
	b := team.Team{ID: 2, Number: 102, Name: "Bravo"}
	c := team.Team{ID: 3, Number: 103, Name: "Charlie", DivisionID: 6}

	kept, dropped := splitTeamsWithoutDivision([]team.Team{a, b, c})
	if len(kept) != 2 || kept[0].ID != 1 || kept[1].ID != 3 {
		t.Errorf("kept = %+v, want Alpha and Charlie", kept)
	}
	if len(dropped) != 1 || dropped[0].ID != 2 {
		t.Errorf("dropped = %+v, want Bravo", dropped)
	}
	w := noDivisionWarning(dropped)
	for _, want := range []string{"1 selected team", "102 Bravo", "no division"} {
		if !strings.Contains(w, want) {
			t.Errorf("warning %q does not mention %q", w, want)
		}
	}

	kept, dropped = splitTeamsWithoutDivision([]team.Team{b})
	if len(kept) != 1 || dropped != nil {
		t.Errorf("all-undivided split = %+v / %+v, want everything kept", kept, dropped)
	}
	if got := noDivisionWarning(nil); got != "" {
		t.Errorf("empty warning = %q, want none", got)
	}
}

// TestPreviewLeavesOutTeamsWithoutDivision is the end-to-end case. A
// selected team with no division used to be dropped silently when it
// sorted last, and anywhere else it shifted the per-division team indices
// so validation failed with "team 0 does not appear in schedule". The
// team is created first here so it sorts first, the failing case; it is
// now left out before generation and named.
func TestPreviewLeavesOutTeamsWithoutDivision(t *testing.T) {
	m, d := newTestModule(t)

	stray := team.Team{Name: "Stray Team", Number: 799, RegionID: ensureDivisionRegion(t, d).ID}
	if err := d.Omit("Division").Create(&stray).Error; err != nil {
		t.Fatalf("create undivided team: %v", err)
	}
	if stray.DivisionID != 0 {
		t.Fatalf("stray team division = %d, want 0", stray.DivisionID)
	}

	phase, fields, selected := seedWeaveEvent(t, m, d)

	body := previewPackingSchedule(t, m, phase.ID, fields, append([]team.Team{stray}, selected...))
	if !strings.Contains(body, "799 Stray Team") || !strings.Contains(body, "no division") {
		t.Errorf("preview does not name the team left out:\n%s", body)
	}

	var count int64
	if err := d.Model(&MatchPlacement{}).
		Where("phase_id = ? AND team_id = ?", CandidatePhase, stray.ID).
		Count(&count).Error; err != nil {
		t.Fatalf("count stray placements: %v", err)
	}
	if count != 0 {
		t.Errorf("stray team has %d candidate placements, want 0", count)
	}
	if got := candidateMatchNumbers(t, d); len(got) != len(selected) {
		t.Errorf("candidate placements = %d, want one per divided team (%d)", len(got), len(selected))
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
// the router and returns the rendered body. Trailing extra arguments are
// name/value pairs added to the form, so a caller can choose the pack
// layout or any other field the form carries.
func previewPackingSchedule(t *testing.T, m *Module, phaseID uint, fields []Field, teams []team.Team, extra ...string) string {
	t.Helper()

	if len(extra)%2 != 0 {
		t.Fatal("previewPackingSchedule extras must be name/value pairs")
	}

	form := url.Values{}
	for i := 0; i+1 < len(extra); i += 2 {
		form.Set(extra[i], extra[i+1])
	}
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
			if strings.Contains(page, "schedule-break") {
				t.Error("schedule page draws a break band; reserved numbers are simply skipped")
			}
			if tc.packing {
				if strings.Contains(page, "<td>3</td>") {
					t.Error("schedule page shows a match row for the reserved number")
				}
			}
		})
	}
}

// TestGenerateDivisionScheduleParsesPackLayout covers the form seam: the
// pack_layout value decides how generateDivisionSchedule numbers the
// blocks it hands back, and anything that is not weave (including no
// field at all, which is every form written before weaving existed)
// keeps the classic end-to-end blocks.
func TestGenerateDivisionScheduleParsesPackLayout(t *testing.T) {
	_, d := newTestModule(t)
	region := ensureDivisionRegion(t, d)

	alphaTeams := seedDivisionTeams(t, d, region, 740, "Parse Alpha", 4)
	betaTeams := seedDivisionTeams(t, d, region, 750, "Parse Beta", 4)
	alpha := alphaTeams[0].Division
	beta := betaTeams[0].Division
	var teams []team.Team
	teams = append(teams, alphaTeams...)
	teams = append(teams, betaTeams...)

	firstField := seedPinnedField(t, d, "Parse Arena", alpha)
	secondField := seedPinnedField(t, d, "Parse Annex", beta)
	fields := []Field{firstField, secondField}

	packing := map[uint]team.DivisionPacking{
		alpha.ID: {GroupID: 1, GroupName: "Upper", Order: 1},
		beta.ID:  {GroupID: 2, GroupName: "Open", Order: 2, Break: 1},
	}

	tests := []struct {
		name      string
		value     string
		want      schedgen.PackLayout
		wantWaves [][]int
		wantBreak []int
	}{
		{
			name:      "absent field keeps blocks",
			value:     "",
			want:      schedgen.PackLayoutBlocks,
			wantWaves: [][]int{{1, 2}, {4, 5}},
			wantBreak: []int{0, 1},
		},
		{
			name:      "blocks stays blocks",
			value:     "blocks",
			want:      schedgen.PackLayoutBlocks,
			wantWaves: [][]int{{1, 2}, {4, 5}},
			wantBreak: []int{0, 1},
		},
		{
			name:      "weave alternates",
			value:     "weave",
			want:      schedgen.PackLayoutWeave,
			wantWaves: [][]int{{1, 3}, {2, 4}},
			wantBreak: []int{0, 0},
		},
		{
			name:      "weave survives odd casing",
			value:     "WEAVE",
			want:      schedgen.PackLayoutWeave,
			wantWaves: [][]int{{1, 3}, {2, 4}},
			wantBreak: []int{0, 0},
		},
		{
			name:      "nonsense falls back to blocks",
			value:     "sideways",
			want:      schedgen.PackLayoutBlocks,
			wantWaves: [][]int{{1, 2}, {4, 5}},
			wantBreak: []int{0, 1},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			form := url.Values{}
			if tc.value != "" {
				form.Set("pack_layout", tc.value)
			}
			form.Set("schedule_type", "OneShot")
			r := httptest.NewRequest("POST", "/", strings.NewReader(form.Encode()))
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")

			c := schedgen.Config{Fields: 2, Positions: 2, Teams: 8, Rounds: 1}
			s, _, err := generateDivisionSchedule(r, nil, c, fields, teams, nil, packing)
			if err != nil {
				t.Fatalf("generate: %v", err)
			}
			if s.Config.PackLayout != tc.want {
				t.Errorf("layout = %q, want %q", s.Config.PackLayout, tc.want)
			}
			if len(s.PackBlocks) != 2 {
				t.Fatalf("blocks = %d, want 2", len(s.PackBlocks))
			}
			for i, blk := range s.PackBlocks {
				if !slices.Equal(blk.Waves, tc.wantWaves[i]) {
					t.Errorf("block %d waves = %v, want %v", i, blk.Waves, tc.wantWaves[i])
				}
				if blk.BreakBefore != tc.wantBreak[i] {
					t.Errorf("block %d break = %d, want %d", i, blk.BreakBefore, tc.wantBreak[i])
				}
			}
		})
	}
}

// TestPreviewPackingWeaveAlternatesWaves weaves the event the blocks test
// runs end to end: two divisions on their own fields, a declared break
// between the groups. Under weave the waves alternate pack by pack, so
// the numbers stay dense (the declared break leaves no gap), the block
// table lists each pack's scattered numbers, and the accepted schedule
// draws no break band.
// seedWeaveEvent seeds two divisions in two pack groups, each pinned to
// its own field, and a division-aware OneShot phase: the smallest event a
// woven preview alternates (Alpha takes 1 and 3, Beta 2 and 4). It
// returns the phase, the fields to post, and every team.
func seedWeaveEvent(t *testing.T, m *Module, d *db.DB) (GamePhase, []Field, []team.Team) {
	t.Helper()
	ctx := context.Background()
	region := ensureDivisionRegion(t, d)

	seedFieldPosition(t, d, "Weave Left")
	seedFieldPosition(t, d, "Weave Right")

	alpha := seedDivisionTeams(t, d, region, 720, "Weave Alpha", 4)[0].Division
	beta := seedDivisionTeams(t, d, region, 730, "Weave Beta", 4)[0].Division
	firstField := seedPinnedField(t, d, "Weave Arena", alpha)
	secondField := seedPinnedField(t, d, "Weave Annex", beta)
	fields := []Field{firstField, secondField}

	first := team.PackGroup{Name: "Weave Flights", Order: 1}
	second := team.PackGroup{Name: "Weave Night", Order: 2, BreakBefore: 1}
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

	phase := createPhase(t, d, GamePhase{
		Name:          "Woven Phase",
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

	return phase, fields, selected
}

// scheduleGridRows reads the (R, M) pair of every grid row, in page order,
// from a rendered preview or schedule page.
func scheduleGridRows(body string) [][2]int {
	re := regexp.MustCompile(`<tr>\s*<td>(\d+)</td>\s*<td>(\d+)</td>`)
	var rows [][2]int
	for _, m := range re.FindAllStringSubmatch(body, -1) {
		r, _ := strconv.Atoi(m[1])
		n, _ := strconv.Atoi(m[2])
		rows = append(rows, [2]int{r, n})
	}
	return rows
}

func TestPreviewPackingWeaveAlternatesWaves(t *testing.T) {
	m, d := newTestModule(t)
	phase, fields, selected := seedWeaveEvent(t, m, d)

	body := previewPackingSchedule(t, m, phase.ID, fields, selected, "pack_layout", "weave")
	if strings.Contains(body, `type="hidden" name="pack_layout"`) {
		t.Error("preview's Accept form still carries pack_layout, which Accept never reads")
	}
	if got := candidateMatchNumbers(t, d); !slices.Equal(got, []int{1, 1, 2, 2, 3, 3, 4, 4}) {
		t.Errorf("placement match numbers = %v, want [1 1 2 2 3 3 4 4]", got)
	}
	for _, want := range []string{"1, 3", "2, 4", "alternate wave by wave"} {
		if !strings.Contains(body, want) {
			t.Errorf("preview does not carry %q", want)
		}
	}
	if strings.Contains(body, "end to end") {
		t.Error("preview still describes the blocks layout under weave")
	}
	// The grid runs in play order with each pack's single round
	// shown as round 1; walking the block-major Rounds instead read
	// 1, 3 then 2, 4 under a "round 2", which looked like blocks.
	want := [][2]int{{1, 1}, {1, 2}, {1, 3}, {1, 4}}
	if got := scheduleGridRows(body); !slices.Equal(got, want) {
		t.Errorf("preview grid (R, M) = %v, want %v", got, want)
	}
	var rounds []int
	if err := d.Model(&MatchPlacement{}).Where("phase_id = ?", CandidatePhase).Distinct("round").Pluck("round", &rounds).Error; err != nil {
		t.Fatalf("candidate rounds: %v", err)
	}
	if !slices.Equal(rounds, []int{0}) {
		t.Errorf("candidate rounds = %v, want [0]: each pack plays one round", rounds)
	}

	code, _, _ := routerReq(t, m, adminContext(), "POST",
		fmt.Sprintf("/ui/mod/game/schedule/phases/%d/accept-schedule", phase.ID), "")
	if code != 303 {
		t.Fatalf("accept status = %d, want 303", code)
	}

	code, page, _ := routerReq(t, m, adminContext(), "GET",
		fmt.Sprintf("/ui/mod/game/schedule/phases/%d", phase.ID), "")
	if code != 200 {
		t.Fatalf("schedule page status = %d, want 200", code)
	}
	if strings.Contains(page, "schedule-break") {
		t.Error("schedule page draws a break band although weaving leaves no gap")
	}
	if got := scheduleGridRows(page); !slices.Equal(got, want) {
		t.Errorf("accepted schedule (R, M) = %v, want %v", got, want)
	}
}

// TestPhaseScheduleShowsProposal covers reviewing a candidate after its
// preview page is gone: the next phase up, with no schedule of its own,
// shows the stored candidate marked (Proposed) with an Accept form for a
// scheduler, and nothing else ever does.
func TestPhaseScheduleShowsProposal(t *testing.T) {
	m, d := newTestModule(t)
	phase, fields, selected := seedWeaveEvent(t, m, d)
	later := createPhase(t, d, GamePhase{Name: "Later Phase", ScheduleType: "OneShot"})

	schedulePage := func(ctx context.Context, id uint) string {
		t.Helper()
		code, body, _ := routerReq(t, m, ctx, "GET", fmt.Sprintf("/ui/mod/game/schedule/phases/%d", id), "")
		if code != 200 {
			t.Fatalf("schedule page %d status = %d, want 200", id, code)
		}
		return body
	}
	acceptForm := fmt.Sprintf(`action="%d/accept-schedule"`, phase.ID)

	// No candidate yet: nothing is proposed anywhere.
	if body := schedulePage(adminContext(), phase.ID); strings.Contains(body, "(Proposed)") {
		t.Error("phase shows a proposal before any preview")
	}
	_, list, _ := routerReq(t, m, adminContext(), "GET", "/ui/mod/game/schedule/", "")
	if strings.Contains(list, "View Schedule (Proposed)") {
		t.Error("phase list offers a proposal before any preview")
	}

	previewPackingSchedule(t, m, phase.ID, fields, selected, "pack_layout", "weave")

	body := schedulePage(adminContext(), phase.ID)
	if !strings.Contains(body, "(Proposed)") {
		t.Fatal("next phase up does not show the stored candidate as proposed")
	}
	if got, want := scheduleGridRows(body), [][2]int{{1, 1}, {1, 2}, {1, 3}, {1, 4}}; !slices.Equal(got, want) {
		t.Errorf("proposed grid (R, M) = %v, want %v", got, want)
	}
	if !strings.Contains(body, acceptForm) {
		t.Error("proposed schedule offers a scheduler no Accept form")
	}
	if body := schedulePage(noPermContext(), phase.ID); strings.Contains(body, acceptForm) {
		t.Error("proposed schedule offers Accept without GAME:SCHEDULE")
	}
	if body := schedulePage(adminContext(), later.ID); strings.Contains(body, "(Proposed)") {
		t.Error("a phase that is not next up shows the candidate")
	}
	_, list, _ = routerReq(t, m, adminContext(), "GET", "/ui/mod/game/schedule/", "")
	if !strings.Contains(list, "View Schedule (Proposed)") {
		t.Error("phase list does not link the proposal")
	}

	code, _, _ := routerReq(t, m, adminContext(), "POST",
		fmt.Sprintf("/ui/mod/game/schedule/phases/%d/accept-schedule", phase.ID), "")
	if code != 303 {
		t.Fatalf("accept status = %d, want 303", code)
	}

	// Accepted: the phase shows its own schedule and the candidate is gone.
	if body := schedulePage(adminContext(), phase.ID); strings.Contains(body, "(Proposed)") {
		t.Error("accepted schedule still marked proposed")
	}
	if body := schedulePage(adminContext(), later.ID); strings.Contains(body, "(Proposed)") {
		t.Error("next phase shows a proposal after the candidate was accepted")
	}
}

// TestSelectTeamsPackLayoutSelect covers the select's appearance: it
// shows when the event has packed divisions and a division-aware phase,
// and stays away otherwise, so an unpacked event is not lectured about
// a choice it cannot make.
func TestSelectTeamsPackLayoutSelect(t *testing.T) {
	m, d := newTestModule(t)
	region := ensureDivisionRegion(t, d)
	alpha := seedDivisionTeams(t, d, region, 780, "Shown Alpha", 2)[0].Division

	phase := createPhase(t, d, GamePhase{
		Name:          "Select Shown",
		ScheduleType:  "OneShot",
		DivisionAware: true,
	})
	path := fmt.Sprintf("/ui/mod/game/schedule/phases/%d/select-teams?st=OneShot", phase.ID)

	code, body, _ := routerReq(t, m, adminContext(), "GET", path, "")
	if code != 200 {
		t.Fatalf("select-teams status = %d, want 200 (body %s)", code, body)
	}
	if strings.Contains(body, `name="pack_layout"`) {
		t.Error("select offers a pack layout although no division is packed")
	}

	group := team.PackGroup{Name: "Shown Flights", Order: 1}
	if err := d.Create(&group).Error; err != nil {
		t.Fatalf("create pack group: %v", err)
	}
	if err := d.Create(&team.PackGroupMember{PackGroupID: group.ID, DivisionID: alpha.ID}).Error; err != nil {
		t.Fatalf("create pack group member: %v", err)
	}

	code, body, _ = routerReq(t, m, adminContext(), "GET", path, "")
	if code != 200 {
		t.Fatalf("select-teams status = %d, want 200", code)
	}
	for _, want := range []string{`name="pack_layout"`, "Blocks (each pack end to end)", "Weave (alternate packs wave by wave)"} {
		if !strings.Contains(body, want) {
			t.Errorf("select body does not contain %q", want)
		}
	}
}
