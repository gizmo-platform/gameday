# Packing groups: authoring which divisions share a wave

**Date:** 2026-11-28
**Status:** implemented and merged to the branch; this file is now a
record of the design and the decisions taken. The **block layout**
decided here is under revision: seeing it on the real board, the
operator wants packs to alternate wave by wave instead of end to end,
which is proposed in `2026-11-29-division-packing-weave.md`. Pack
groups themselves (schema, UI, pins, warnings, numbering) are unaffected
by that change.
**Area:** `modules/team` (new tables + CRUD UI), `pkg/schedgen` division
interleave (`division.go`), `modules/game` schedule generation
(`schedule.go`), schedule templates

## The observation that prompted it

A live database held this proposed schedule (`match_placements` with
`phase_id = 99`, the candidate phase): 16 teams, four divisions of four,
3 fields × 4 positions, `BESTFinals` per division (a division's four
rotation matches on one field, all in a single round). Field pins
(`field_divisions`): Field 1 → Open **and** UIL-L, Field 2 → UIL-M,
Field 3 → UIL-S.

| Match | Field 1 | Field 2 | Field 3 |
|-------|---------|---------|---------|
| 1-4   | Open    | UIL-M   | UIL-S   |
| 5-8   | UIL-L   | *idle*  | *idle*  |

The interleave did fire — matches 1-4 are three-division merges — but
the shape the operator expected was *all the UIL divisions in one block
and the Open division in another*:

| Match | Field 1 | Field 2 | Field 3 |
|-------|---------|---------|---------|
| 1-4   | UIL-L   | UIL-M   | UIL-S   |
| 5-8   | Open    | *idle*  | *idle*  |

Both are eight waves; the difference is **intent**. In the first table
the mixed waves are an accident of which division the compactor placed
first (`divConfigs` sorts by ascending division ID,
`modules/game/schedule.go:863-866`; Open is ID 1, so Open took the head
of every wave). The second table says "this block is the UIL finals,
this block is the Open finals".

## Operator decisions locked in

From the review session:

- **Reservations are out.** After bracketization the event optimizes for
  *production*, not throughput. Slowing the day to get a clean look is
  acceptable; a grouping that lengthens the event is reported, not
  avoided.
- **Target Finals shape:** the three UIL divisions ping-pong perfectly
  on three fields, then **UIL gets a one-match break**, then **Open
  plays the center field alone**.
- **Target Wildcard shape:** a **UIL-{L,M} block** (two fields busy,
  third idle), then a **two-field Open block** leaving the third idle.
- **Pins exist for variance reduction:** once play is bracketized a
  division only ever sees the same field, so a differently-built field
  affects only one division's teams. Pins stay the sole authority on
  *space*; packing is a decision about *time*.
- A differently-built field affects only teams within one division, so
  a bracketized phase pinning a division to more than one field is
  worth a warning.
- Open sharing Field 1 with UIL-L in the current data is deliberate;
  do not "fix" the greedy packer — give the operator the knob instead.

## The rule

Give a division a **packing group**. Matches may share a wave only when
every match in it belongs to the same group; within a group the
existing greedy first-fit still packs, so a group's divisions
ping-pong across the group's fields exactly as they do today. Groups
are laid out as **contiguous blocks of match numbers**, in the
authored group order, with an optional break of N unused match numbers
before each group's block.

- **Default is today.** A division with no group joins the implicit
  default group, and a schedule whose divisions are all ungrouped is
  **byte-identical** to what the code produces now (there is a golden
  test for this — see Tests). Nothing changes for an existing event
  until someone assigns a group.
- **Pins stay the authority on fields.** A group grants no field and
  takes none away; it decides only who may occupy a wave together and
  in what block order.
- **`NoCompact` still outranks grouping.** The group *permits* merging
  within a block; it never requires it. The existing veto
  (`division.go:270-279`) stays as-is.
- **Waves never merge across a group boundary**, even when fields
  would allow it. That is the feature, and its cost (below), which the
  operator accepts.

## The cost, stated plainly

Blocking a legal merge can make the schedule **longer**. Today a small
division can borrow another block's idle field and avoid a wave of its
own; grouping forbids the borrow. Concrete case, 3 fields:

| Division | Pinned | Waves |
|----------|--------|-------|
| UIL-L    | f1     | 4     |
| UIL-M    | f2     | 4     |
| UIL-S    | f3     | 4     |
| Open     | f3     | 2     |

Ungrouped: 8 waves — Open rides Field 3 in waves 1-2 while UIL-L and
UIL-M run. Grouped: 10 waves. In the operator's actual database the
trade is free (eight waves either way, Field 1 being the binding
constraint), but it is not free in general, so the preview reports
both numbers whenever any group is set (see Visibility).

## Schema

New tables in the **team module** (alongside `Division`,
`modules/team/team.go:53-58`), registered in `Migrate()` next to the
existing `AutoMigrate(Division{})` (`team.go:155`):

```go
// modules/team/packing.go (new file)
type PackGroup struct {
    ID          uint
    Name        string `gorm:"uniqueIndex"`
    Order       int    // block order; lower runs earlier
    BreakBefore int    // unused match numbers skipped before this block
    Members     []PackGroupMember
}

type PackGroupMember struct {
    ID          uint
    PackGroupID uint
    DivisionID  uint `gorm:"uniqueIndex"` // one group per division, in the schema
    FieldID     *uint // optional: narrow this division to this pinned field
}
```

- **Normalized, not a string column.** The `uniqueIndex` on
  `DivisionID` enforces the one-group-per-division invariant in the
  schema (a free-text column lets "UIL" and "UIL-L" silently become
  two groups), renames are free, and the group row is the natural home
  for `Order`, `BreakBefore`, and per-member field narrowing. This
  supersedes the string-column suggestion in the earlier proposal.
- **Absent membership = implicit default group.** An event that never
  touches the UI behaves exactly as today.
- **`FieldID` may only name a field the division is already pinned
  to** (validated at form save). It narrows *for generation*: the game
  module builds `DivisionConfig.Fields` from the pins and replaces the
  list with `[FieldID]` when set. `pkg/schedgen` never sees it; it
  keeps only the group/block concerns.
- **Onsite-only.** Pins are already local (`field_divisions` is written
  only by the field form, `modules/game/setup.go:249-255`), and
  packing is the same kind of operational judgement. No change to
  `cloud.TeamInfo`, the roster endpoints, or the CSV import; a cloud
  re-import cannot clobber it.

### Group order

Groups are emitted sorted by `(Order, lowest member division ID,
name)`; the implicit default group participates with `Order = 0` and
no break. Deterministic, explicit where the author cared, and — unlike
the motivating case's accidental ID ordering — stable across renames
and re-creations.

## schedgen change

`pkg/schedgen/common.go` — `DivisionConfig` (line 135) gains:

```go
PackGroupID int // 0 = implicit default group
PackOrder   int // block order from the group row
PackBreak   int // unused match numbers before this group's block
```

`pkg/schedgen/division.go` — `interleave` (line 162) is the only place
that merges waves, so it is the only place the rule lives. The current
shape collects every division's round-`r` matches, flattens them
(:238-242), and first-fits them into slots (:257-317). Grouping
changes the traversal, not the packing:

1. **Partition the results by group before the round loop.** Process
   groups in `(PackOrder, lowest division ID)` order. Within a group,
   run the existing per-round collection, flatten, and first-fit code
   **unchanged** (including the `NoCompact` veto at :270-279 and the
   field/seat collision checks at :282-296 — they stay byte-identical
   logic).
2. **Emit blocks sequentially**: each group's waves append to the
   merged schedule's wave sequence, preceded by its `PackBreak` unused
   match numbers. A group's divisions still ping-pong with each other
   exactly as today; two groups' matches can never land in one wave
   because they are never offered to the same slot list.
3. **The break consumes match numbers and creates no rows.** No empty
   `Match` or placeholder `MatchPlacement` is ever emitted. This was
   verified against the consumers:
   - **Clock** (`modules/game/clock_match.go`): `clockMatchTarget`
     builds its view from `nonTerminalMatchNumbers` (:51), a sorted
     deduplicated list of match numbers **that have placements**, and
     `computeClockTargets` (:81) picks `cur`/`next` by list position
     (or, for the operator's `NextMatch` override, the first number
     `> override`). Nothing assumes consecutive numbering: a break
     number has no placements, is simply absent from the list, and the
     clock steps from the last pre-break match straight to the first
     post-break one. An override pointing *at* a break number falls
     back to the lowest non-terminal match rather than failing. Only
     an empty list errors (`errClockNoMatches`, :19). Verified against
     the source, not just the subagent report that first established
     it.
   - **Validate** (`score.go:160`): skips per-team round counts for
     `Interleaved` schedules (:173) and checks team *presence*, not
     numbering density. Unaffected.
   - **Score** (`score.go:25`): iterates `match.Placements`; no rows
     means no effect. A numbering gap cannot corrupt replay or
     opponent metrics because those are computed from placements.
   - **Plates**: `fieldPlateCurrentMatch` / `matchPlateCurrent` scan
     for the lowest *non-terminal placement* — a number with no rows
     cannot be "current". Unaffected.
   - **Cloud push/pull**: placements are carried as-is; the cloud
     Schedules/Scorecards pages show rows for the numbers that exist.
     The gap shows on cloud as a skipped number with no BREAK band
     (the band is onsite-authored display state); accepted as a
     cosmetic difference.
   - **Announcer/sfx/event bus**: consume `game.clock.*`, never match
     numbers. Unaffected.

   What *does* need changing is the preview write loop
   (`modules/game/schedule.go:779-790`): `Match: mNum +
   rNum*len(round.Matches) + 1` assumes every round has the same match
   count — true today, false once blocks and breaks exist (and
   already fragile for multi-round interleaved schedules whose rounds
   differ in length). It becomes a **running counter** that increments
   by `len(round.Matches)` per round and by the round's break count,
   producing byte-identical numbers for ungrouped schedules.

4. **Report the blocks** on the merged `Schedule`, following the
   `WidthDegraded`/`WidthReason` pattern (`common.go:185-192`):

```go
// Schedule gains:
PackBlocks []PackBlock

type PackBlock struct {
    GroupID       uint   // 0 = implicit default group
    GroupName     string // "Default" for the implicit group
    DivisionIDs   []uint
    FirstMatch    int    // one-based, matches MatchPlacement.Match
    LastMatch     int
    BreakBefore   int
    UngroupedWaves int   // wave count if every division were one group
}
```

   The ungrouped wave count is cheap to compute (pure CPU over the
   same sub-schedules) and is what powers the honest preview line.

## Game module plumbing

`modules/game/schedule.go:generateDivisionSchedule` (:822) already
builds `divisionFields`, `divisionTeams`, and `divisionNoCompact` from
preloaded relations. Changes:

- Ask the team module for the packing table once per generation:
  `tm.DivisionPacking(ctx) (map[uint]team.DivisionPacking, error)`
  (new method, one join query — explicit rather than relying on
  `Preload("Division.PackGroup")` through `ListTeams`, which every
  other caller would pay for whether or not anything is grouped).
  Returns group ID, order, break, and the narrowed field per division.
- Populate `DivisionConfig.PackGroupID/PackOrder/PackBreak` next to
  `NoCompact` (:854-860), and narrow `Fields` to the member's
  `FieldID` when set (`schedule.go:827-832`).
- Replace the ID-only sort (:863-866) with
  `(PackOrder, PackGroupID, ID)` — group order first, division ID as
  the tie-break it already is.
- The preview handler passes `schedule.PackBlocks` into
  `schedule_preview.p2`; the accept flow needs **no change** — it
  re-points the candidate rows' `PhaseID` and the (gap-bearing)
  `Match` numbers ride along untouched.

## UI

**Team module** (`TEAM:ADMIN`-guarded, mirroring the division CRUD at
`team.go:110-115`):

- New **Packing** child under the Team nav, next to Divisions: list of
  groups (name, order, break, member divisions with their chosen field,
  and any **unassigned divisions** called out so a forgotten division
  is visible), add/edit/delete pages. Members are division checkboxes;
  the per-member field dropdown lists only that division's pinned
  fields (empty = use all pins); save refuses a field the division is
  not pinned to and a division already in another group.
- `views/team/divisions/list.p2` gains a group column (Preload the
  membership on `uiViewListDivisions`, `team.go:601`).
- `uiViewUpsertDivision` currently saves only `Name` — `NoCompact` is
  model-only with no UI. Not in scope; noted so nobody assumes the
  packing UI replaced it.

**Schedule preview** (`views/game/schedule_preview.p2`): a block
summary table above the grid — one row per `PackBlock`: group,
divisions, fields used, wave range, break, and the honest line when
any group is set: "9 waves as grouped; 8 waves with all divisions
packed together." (from `UngroupedWaves`).

**Schedule page** (`views/game/schedule.p2`): render a **BREAK band**
over any match number in `1..maxMatch` with no placements. Numbering
is dense today, so a gap can only be a break; this needs no new
storage, works identically for the candidate preview and accepted
phases, and survives pushes (the band is display state, the gap is
the data).

## Validation (generation-time, not LintConfig)

Pack groups live in the onsite database, not in the game setup YAML,
so `LintConfig` (`modules/game/lint.go:19`) never sees them. Checks
instead land at form save and generation:

- **Form save:** membership field outside the division's pins →
  refuse; division already in a group → the checkbox UI prevents it,
  the unique index enforces it.
- **Generation (slog.Warn + preview notification):**
  - two members of one group whose (possibly narrowed) field sets
    collide cannot ping-pong — they serialize inside their own block;
  - a division in a **bracketized phase** (`Role` Semifinal, Final, or
    Wildcard) pinned to more than one field — against the stated
    variance-reduction purpose of bracketization;
  - the grouped-vs-ungrouped wave cost line.

## Worked examples (the operator's own numbers)

**Finals target** — groups: `UIL Finals` {L→f1, M→f2, S→f3}, order 1,
break 0; `Open Finals` {Open}, order 2, `BreakBefore: 1`. BESTFinals,
four teams per division, 3 fields:

| Match | Field 1 | Field 2 | Field 3 |
|-------|---------|---------|---------|
| 1-4   | UIL-L   | UIL-M   | UIL-S   |
| 5     | *BREAK* | *BREAK* | *BREAK* |
| 6-9   | Open    | *idle*  | *idle*  |

9 numbered waves, 8 carrying matches. One caveat to be explicit about:
"Open plays the **center** field" additionally requires Open's pin to
be Field 2 (today it is Field 1); the membership `FieldID` cannot
contradict the pins by design.

**Wildcard target** — same partition. A member with no entrants in a
phase simply is not in that phase's block, which is exactly why the
same event-wide grouping yields the Wildcard shape with **no
phase-level flag**: with S absent, the UIL block is L+M on two fields,
third idle; Open's block then runs on its pinned fields. For 16 teams
(8 Open + L 4 + M 4, 12 seats per wave):

| Match | Field 1 | Field 2 | Field 3 |
|-------|---------|---------|---------|
| 1     | UIL-L   | UIL-M   | *idle*  |
| 2     | *BREAK* | *BREAK* | *BREAK* |
| 3     | Open    | Open    | *idle*  |

**Cost case** — the 8→10 wave example above, shown on the preview as
"grouped is 2 waves longer", never silently.

**Known limitation (deferred to a v2 note):** Open's field *count*
differs between the two target phases (1 field in Finals, 2 in the
Wildcard). `FieldID` is event-wide narrowing, so it fits Finals
(narrow to center) but then also narrows the Wildcard. The event-wide
group partition holds for both phases; the per-phase field choice does
not. The escape hatch mirrors what the operator already does — edit
the pins/membership before generating the other phase (the accepted
Semifinals in the live DB prove pins are edited mid-event today). A
form-level per-phase override on the select-teams page (ephemeral,
like `active_positions`) is the clean v2 if mid-event editing gets
old.

## Tests

`pkg/schedgen/division_test.go` (following the existing
`TestInterleave_*` / `TestGenerateDivisionSchedule_*` families):

- `TestGenerateDivisionSchedule_UngroupedGolden` — a four-division
  ungrouped run serialized to JSON before and after the change; the
  regression bar for the whole feature;
- `TestInterleave_GroupedBlocksContiguous` — the motivating shape:
  UIL block waves 1-4, Open block after, same total wave count;
- `TestInterleave_GroupsNeverMergeAcrossBoundary` — legal cross-group
  field combinations are refused;
- `TestInterleave_BreakBeforeConsumesMatchNumbers` — break numbers
  exist in the reported block ranges and no wave contains an empty
  match;
- `TestInterleave_GroupOrderIndependentOfInputOrder` — shuffling
  `divConfigs` cannot change the output;
- `TestInterleave_NoCompactInsideGroup` — the veto still refuses
  cross-division merges within a block;
- `TestInterleave_GroupMemberWithNoMatches` — a group division absent
  from the phase (empty `TeamIndices` filtered upstream; simulated via
  shorter sub-schedule) does not error or create ghost waves;
- `TestInterleave_MixedGroupedAndUngrouped` — ungrouped divisions
  share the implicit group and merge only with each other;
- `TestInterleave_MixedWidthsInsideGroupKeepSeatsUnique` — the
  existing mixed-width guarantee still holds under grouping.

`modules/team/packing_test.go`: CRUD round-trip, one-group-per-
division unique index, field-narrowing validation against pins,
`DivisionPacking` map correctness.

`modules/game/packing_test.go`: `generateDivisionSchedule` threads
group/order/break/field from division rows (one table over grouped,
ungrouped, and `NoCompact` divisions); the preview write loop's
running counter reproduces today's numbering for ungrouped schedules
and skips the break numbers for a grouped one.

Full bar: `go build ./... && go test ./...`, plus all seven
`test_data/*.yml` fixtures lint clean (`go run . debug game lint
<file>` — positional arg, no `-f`).

## Commit order

1. `modules/team`: `PackGroup`/`PackGroupMember` models + `Migrate()`
   registration + CRUD + Packing UI pages + tests;
2. `pkg/schedgen`: `DivisionConfig` fields + block-sequential
   interleave + `PackBlocks` reporting + tests (golden test lands with
   this commit, proving default behavior is untouched);
3. `modules/game`: `DivisionPacking` threading, group-ordered
   `divConfigs`, running match counter, preview block summary + tests;
4. BREAK band rendering in `schedule.p2`;
5. generation-time warnings (field collision, bracketization
   multi-field pin);
6. docs: AGENTS.md (new `#### Packing Groups` subsection under
   Division-Aware Scheduling, coverage + Location entries), this file
   moved from plan to record.

## Deviations from the plan

Everything above was built as designed; six details differ from the
letter of the plan and are recorded so a later reader does not look
for something that is not there.

1. The ungrouped golden regression test is
   `TestInterleave_UngroupedGolden` in `pkg/schedgen/packing_test.go`,
   not in `division_test.go`. All the new schedgen tests landed in a
   dedicated `packing_test.go` alongside the existing `TestInterleave_*`
   family rather than being spread between two files.
2. The preview template reads the match numbers through two chained
   `{% with %}` tags (`roundNumbers`, then `matchNum`). Pongo2 cannot
   parse a double subscript (`{{ matchNumbers[a][b] }}`) and has no
   `{% set %}`, so the nesting is the only way to index a list of
   lists in the template.
3. The schedule page's break band spans `{{ gridCols }}` columns,
   computed in Go in `uiViewPhaseSchedule` rather than derived in the
   template, because the colspan needs `2 + fields × positions` and
   pongo2 arithmetic on the two separate context lists is not worth it.
4. Break bands are inserted by `insertBreakBands` **before** the
   completed-match filter runs, and every synthetic band row carries
   `Completed: false`, so a break inside the active phase survives the
   filter. They are skipped by the CSV export and never reach the
   cloud (accepted cosmetic difference: the cloud's pushed schedule
   has the same numbering gaps but no visible band).
5. `packCostLine` reads the **first non-zero** `UngroupedWaves` it
   finds while summing rather than `PackBlocks[0].UngroupedWaves`.
   `pkg/schedgen` stores the figure on every block, so the two agree
   today, but the positional read would silently print nothing if the
   first block ever carried a zero.
6. Two extras the plan did not list: `TestPackGroupBreakClamp` in
   `modules/team/packing_test.go` pins the `break_before` clamping
   rules (over the bound → `maxPackBreak`, negative or unparseable →
   0), and the game module emits a third warning the plan only
   implied — a pack group whose members' field pins collide — naming
   both divisions and the shared field.

A test-writing note worth keeping: the implicit (ungrouped) group
sorts **first**, at order 0, not last. That is intentional and already
asserted by `TestInterleave_MixedGroupedAndUngrouped`; the threading
test's first draft assumed otherwise.

## Application to the live event (after approval + implementation)

1. Create `UIL Finals` {L(f1), M(f2), S(f3)} order 1 and `Open Finals`
   {Open} order 2 `BreakBefore: 1` in the Packing UI;
2. Pin Open to the center field if the Finals shape wants center;
3. Re-preview Wildcard and Finals at phase 99 and check the two target
   tables and the break position;
4. Accept, then confirm the clock's next-match control skips the break
   number and the plates stay black through it (both verified
   tolerant; this is the confirmation pass).

## Open questions

1. Should `BreakBefore` be exposed per phase on the generation form
   (override the event default) rather than purely on the group? The
   Finals break is wanted; a Wildcard break is plausible-but-unproven.
2. When two groups' pins force them to share a field, is a hard
   refusal in the Packing UI better than the longer schedule plus the
   wave-cost line?
3. Does a phase ever want a different *partition* than the event
   default (finals blocked, seeding thrown together)? If yes it wants
   per-phase group overrides — same seam as the per-phase field
   override in the Known limitation above.
