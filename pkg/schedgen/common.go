package schedgen

import (
	"fmt"
	"log/slog"
)

var (
	generators = make(map[string]GeneratorFactory)
	configs    = make(map[string]GeneratorConfig)
)

// Generator is implemented by schedule generators which produce a
// schedule from inputs.
type Generator interface {
	Generate() (*Schedule, error)
	Score() int
	Validate() error
}

// GeneratorConfig is used to return the limits for a scheduler to be
// templated as default items into other parts of the system.
type GeneratorConfig interface {
	MaxRounds() int
	DefaultRounds() int
	RoundsDynamic() bool
}

// GeneratorFactory produces a generator from a given config.
type GeneratorFactory func(Config) Generator

// RegisterGenerator is called by implementations to add their
// capabilities to the list of generators that are available.
func RegisterGenerator(name string, g GeneratorFactory) {
	if _, exists := generators[name]; exists {
		slog.Warn("Attempted to register duplicated generator", "generator", name)
		return
	}
	generators[name] = g
}

// RegisterGeneratorConfig is called by an implementation to register
// its configuration provider.
func RegisterGeneratorConfig(name string, g GeneratorConfig) {
	if _, exists := configs[name]; exists {
		slog.Warn("Attempted to register duplicated config", "generator", name)
		return
	}
	configs[name] = g
}

// GenerateSchedule is used to wrap all the logic of schedule
// implementations and allow for consumers to just pass a generator
// name and a config and get back a schedule.
func GenerateSchedule(g string, c Config) (*Schedule, error) {
	gf, exists := generators[g]
	if !exists {
		return nil, &UnknownGenerator{msg: "generator does not exist (" + g + ")"}
	}

	// A generator that opts in may narrow the match width below the
	// physical number of positions. The decision is arithmetic, so it
	// happens once here before the generator is built, and a pinned
	// width always wins.
	probe := gf(c)
	var tier TierFunc
	if wd, ok := probe.(WidthDegradable); ok {
		tier = wd.DegradesWidths()
	}
	_, coverage := probe.(WidthCoverage)
	c, report := ResolveWidth(c, tier, coverage)

	gen := gf(c)
	s, err := gen.Generate()
	if err != nil {
		return nil, err
	}
	s.Config = c
	s.ActivePositions = c.ActiveWidth()
	s.WidthDegraded = report.Degraded
	if report.Degraded {
		s.WidthReason = report.Chosen.Reason
	}
	return s, nil
}

// GetConfig returns the configuration implementation for a given
// scheduler if it is registered.
func GetConfig(g string) (GeneratorConfig, error) {
	gf, exists := configs[g]
	if !exists {
		return nil, &UnknownGenerator{msg: "generator does not exist (" + g + ")"}
	}
	return gf, nil
}

// UnknownGenerator is returned when a generator is requested that has
// an unknown name.
type UnknownGenerator struct{ msg string }

func (u UnknownGenerator) Error() string { return u.msg }

// InvariantViolation is returned in the case that an internal
// invariant is not maintained.
type InvariantViolation struct{ msg string }

func (i InvariantViolation) Error() string { return i.msg }

// Config sets up the schedule that should be generated.
type Config struct {
	Fields    int
	Positions int
	Teams     int
	Rounds    int

	// ActivePositions is how many of the Positions positions per
	// field are played on. Zero means "use them all". A generator may
	// choose a smaller number than the physical maximum when the team
	// count does not divide into full waves (see degradation.go); an
	// operator can pin the value to decide for themselves.
	ActivePositions int

	// PackLayout decides how a packed schedule lays its packing
	// blocks' waves out through the day. Only the division interleave
	// reads it.
	PackLayout PackLayout
}

// PackLayout decides how the waves of a packed schedule are laid out in
// the final match numbering.
type PackLayout string

const (
	// PackLayoutBlocks runs each packing block as one contiguous run
	// of match numbers, the blocks end to end in their order, with
	// each block's break reserved ahead of it. It is the zero value,
	// so callers that never set a layout keep the behavior that
	// packing shipped with.
	PackLayoutBlocks PackLayout = ""
	// PackLayoutWeave deals the blocks' waves round-robin — one whole
	// wave from each block in turn, skipping blocks whose waves are
	// spent — and numbers them densely, so the packs progress
	// together through the day instead of running end to end.
	PackLayoutWeave PackLayout = "weave"
)

// ActiveWidth returns how many positions per field matches are played
// on, which is Positions unless a narrower active width was chosen or
// pinned.
func (c Config) ActiveWidth() int {
	if c.ActivePositions > 0 && c.ActivePositions < c.Positions {
		return c.ActivePositions
	}
	return c.Positions
}

// DivisionConfig defines a division for division-aware scheduling.
type DivisionConfig struct {
	ID          int   // Division identifier
	Fields      []int // Pinned field indices (empty = auto-assign)
	Rounds      int   // Optional per-division round count (0 = use global Rounds)
	TeamIndices []int // Team indices belonging to this division
	NoCompact   bool  // When true, matches won't be compacted with other divisions

	// PackingGroupID is the packing group this division belongs to
	// (0 = the implicit default block). Divisions sharing a group
	// pack their matches into one contiguous run of waves.
	PackGroupID int
	// PackOrder orders the packing blocks through the day (lower
	// runs earlier; ties break on the group ID).
	PackOrder int
	// PackBreak reserves that many match numbers before the
	// division's block, consumed as a gap and left unplayed.
	PackBreak int
	// PackName is the block's human-readable name for reports and
	// previews.
	PackName string
}

// Schedule binds all the base types used by different schedules.
type Schedule struct {
	Config Config
	Rounds []Round

	TeamBestScore  int
	TeamWorstScore int
	TeamAvgScore   int

	ClosestReplay      int
	ClosestReplayMatch int
	ClosestReplayRound int

	WorstLocationDiversity   int
	WorstCompetitorDiversity int

	// ConsecutiveSlots counts how often any team's next match lands in
	// the match slot right after its previous one, which leaves the
	// team no time to pit between matches. Zero is the goal, and it is
	// the first thing teams notice.
	ConsecutiveSlots int

	// WorstFieldSpread is the widest gap, over all teams, between the
	// busiest and the quietest field a team plays on. Zero or one means
	// every team plays an even share of its matches on every field the
	// schedule uses; a value near the round count means some team
	// barely ever leaves one field.
	WorstFieldSpread int

	// TeamFields lists, per team index, the fields that team's division
	// may play on.  It is set by the division interleaver and read only
	// by Score: a division confined to one field (a pin) cannot spread
	// its matches, so measuring it against the fields other divisions use
	// would call every such team maximally unbalanced.  Nil (flat
	// schedules, hand-built ones) means every field the schedule uses.
	TeamFields map[int][]int

	// RoundsDynamic is true when the scheduler ignores Config.Rounds
	// and computes rounds dynamically (e.g. BIBD).
	RoundsDynamic bool

	// Interleaved is true when this schedule was produced by
	// GenerateDivisionSchedule interleave step. Validation of
	// per-team round counts happens pre-interleave per division.
	Interleaved bool

	// ActivePositions is how many positions per field this schedule
	// actually plays on, which is Config.Positions unless the width
	// was narrowed. Every emitted match uses this many positions on
	// each field it occupies.
	ActivePositions int

	// WidthDegraded is true when ActivePositions is narrower than
	// Config.Positions, in which case WidthReason explains why in
	// operator-facing prose.
	WidthDegraded bool

	// WidthReason is the reason for a narrowed match width, empty
	// otherwise.
	WidthReason string

	// PackBlocks describes the packing-group blocks of an interleaved
	// schedule in the order they were emitted. It is empty when the
	// schedule was generated as one ungrouped block, which is today's
	// packing behavior.
	PackBlocks []PackBlock
}

// PackBlock describes the waves in the final schedule that belong to a
// single packing group. Waves carries every one-based global match
// number the block occupies, in the order its waves are played, and is
// the authoritative numbering: under a weave the numbers are not
// contiguous, so FirstMatch and LastMatch are only min(Waves) and
// max(Waves), kept for consumers that read a contiguous range.
// UngroupedWaves reports how many waves the same divisions would have
// needed packed together flat, which keeps the cost of blocking merges
// visible to the operator.
type PackBlock struct {
	GroupID        int
	GroupName      string
	DivisionIDs    []int
	FirstMatch     int
	LastMatch      int
	Waves          []int
	BreakBefore    int
	UngroupedWaves int
	// Rounds is how many consecutive entries of Schedule.Rounds this
	// block contributes. The merged Rounds walk is block-major in both
	// layouts, so a block's rounds start where the previous block's
	// end, and a consumer can recover each wave's round within its own
	// block instead of its index into the concatenated walk.
	Rounds int
}

// MatchNumbers assigns a one-based match number to every wave of the
// schedule, index-aligned with a walk of Rounds and their Matches. Without
// packing blocks the numbers are dense from 1, which is what a schedule
// has always had. With them each block's waves take the numbers in its
// Waves list (falling back to its FirstMatch..LastMatch range for a block
// built without one), so a break's reserved numbers stay empty and a
// weave's numbers interleave; waves no block claims continue densely.
// Every consumer that numbers, stores or scores waves reads this one
// list, so no two can disagree about which match a wave is.
func (s *Schedule) MatchNumbers() []int {
	total := 0
	for _, round := range s.Rounds {
		total += len(round.Matches)
	}
	nums := make([]int, 0, total)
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

// Location represents a Field and Position on that field as a unique
// location where a scheduled match happens.
type Location struct {
	Field    int
	Position int
}

func (l Location) String() string {
	return fmt.Sprintf("F%d-P%d", l.Field+1, l.Position+1)
}

// Round keeps track of the matches in a given round.
type Round struct {
	Matches         []Match
	TeamAppearances map[int]int
}

// GetRelativeMatchForTeam returns the match, counting from zero, that
// a team appears in during a round.
func (r Round) GetRelativeMatchForTeam(t int) int {
	return r.TeamAppearances[t]
}

// PositionsPlayedByTeam is used in working out whether or not a round
// improves position diversity.
func (r Round) PositionsPlayedByTeam() map[int]Location {
	out := make(map[int]Location)
	for _, m := range r.Matches {
		for loc, team := range m.Placements {
			out[team] = loc
		}
	}
	return out
}

// Match contains a single match.
type Match struct {
	Placements map[Location]int
	DivisionID int // Division ID (0 if flat scheduling)
}

func (m Match) Team(field, position int) int {
	t, ok := m.Placements[Location{field, position}]
	if !ok {
		return -1
	}
	return t
}

func (m Match) PeerTeams(field, position, maxPositions int) []int {
	ret := []int{}
	for pos := range maxPositions {
		if pos == position {
			continue
		}
		ret = append(ret, m.Team(field, pos))
	}

	return ret
}
