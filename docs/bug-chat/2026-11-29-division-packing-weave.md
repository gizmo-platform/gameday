# Packing layout: weaving packs wave by wave

**Date:** 2026-11-29
**Status:** implemented 2026-11-29 (`PackLayout` + `numberBlockWaves` in
`schedgen`, `pack_layout` select in the game module). Record below.
**Area:** `pkg/schedgen` division interleave (`division.go`),
`modules/game` schedule generation (`schedule.go`, `packing.go`) and its
templates
**Supersedes the layout of:** `2026-11-28-division-packing-affinity.md`,
which is implemented and remains the record of pack groups themselves
(schema, UI, pins, warnings, match numbering).

## Why this exists

The packing work landed as designed: `interleave` lays pack blocks out
**end to end**, so the live event's proposed Finals were the three UIL
divisions on three fields for waves 1-4, a reserved break at 5, and the
Open division alone on the center field for waves 6-9. That is exactly
the shape the 2026-11-28 plan asked for:

> Groups are laid out as **contiguous blocks of match numbers**, in the
> authored group order, with an optional break of N unused match numbers
> before each group's block.

The operator's answer after seeing it on the real board was that this is
not what they wanted. They want the packs to **progress together**, one
pack's wave, then the other pack's wave, alternating down the day:

| Wave | 1 | 2 | 3 | 4 | 5 | 6 | 7 | 8 |
|------|---|---|---|---|---|---|---|---|
| Playing | UIL-L+M+S | Open | UIL-L+M+S | Open | UIL-L+M+S | Open | UIL-L+M+S | Open |

The unit that alternates is a **whole wave** (a pack's concurrent set of
matches), not an individual match: a UIL wave is three matches on three
fields, and an Open wave is that division's four matches on its one
field. A wave belongs to exactly one pack, as it does under blocks; the
only change is the **order** in which whole waves are laid down.

Both shapes satisfy the invariant the whole feature is built on (no wave
mixes packs). They differ only in layout, which is why this is a mode
and not a fix.

## What blocks cost and what a weave costs

Blocking can lengthen the day, because forbidding a cross-pack merge can
deny a small division a borrowed idle field. A weave costs **no
additional waves over the same partition**: it emits the same wave
lists, in a different order. For the live event the two layouts are:

| Layout | Waves | Fields idle during Open waves | Break |
|--------|-------|-------------------------------|-------|
| Ungrouped (today's default) | 8 | none, Open shares waves | none |
| Blocks (built) | 8 + 1 break = 9 numbers | f1, f3 for 4 waves | 1 reserved number |
| Weave (proposed) | 8 | f1, f3 for 4 waves | none |

So the weave gives the operator the pack identity they asked for at the
same cost as the ungrouped schedule, which blocks pay one break for.

## The rule

A generation that packs may lay its blocks out in one of two ways:

- **Blocks** (`sequential`, the current behavior and still the
  default): each block's waves occupy a contiguous run of match
  numbers, blocks in `Order`, `BreakBefore` reserving numbers.
- **Weave** (`alternating`): waves are dealt round-robin across the
  blocks in `Order` — one wave from each block in turn, skipping any
  block whose waves are already spent — and numbered densely.

Formally, replacing the block cursor loop in
`pkg/schedgen/division.go:227 interleave`:

```go
cursor := make([]int, len(blocks))
for more := true; more; {
    more = false
    for _, blk := range blocks {          // blocks already sorted by (order, groupID)
        if cursor[blk.index] >= len(blk.waves) {
            continue
        }
        emit(blk.waves[cursor[blk.index]])  // one whole wave, remapped to global fields
        cursor[blk.index]++
        more = true
    }
}
```

Each emitted wave comes from a single block, so the per-wave seat
uniqueness check (`slotSeats`) applies exactly as it does today and no
new cross-block conflict is possible. `interleaveRounds`
(`division.go:310`) is untouched: the per-block wave contents are
computed identically in both layouts; only the emission order changes.

**Exhausted packs do not pad.** When the packs are unequal (UIL 4 waves,
Open 2), the short pack leaves the rotation and the remaining pack's
waves continue back to back: `U1 O1 U2 O2 U3 U4`. Padding with idle
waves to keep alternation strict is possible but spends real match
numbers, and the 2026-11-28 decision was to report cost rather than
incur it silently. See Open questions.

## Where the mode lives

First cut: **a per-generation choice on the schedule form**, exactly
like `active_positions` already works.

- `select-teams` gains `<select name="pack_layout">` with `Blocks`
  (default) and `Weave`; the preview re-emits it as a hidden field so it
  survives the relative-URL post, the same trick `override` uses.
- It threads into `schedgen.Config` as one new field and decides which
  branch `interleave` takes. No new tables, no migration, no cross-group
  disagreement to resolve, and the preview always shows the layout that
  produced it.
- A stored per-event default (`pack_settings` singleton, team module,
  mirroring the game module's `ClockSettings` idiom) is the obvious
  follow-up if operators stop wanting to choose per generation. It is
  deliberately not in the first cut: the 2026-11-28 plan already flags
  per-phase differences as the likely next need, and a generation-time
  field answers that today.

`BreakBefore` is **inert in weave mode**: a pause "before a block" has
no meaning when the block's waves are scattered. The form should show it
as disabled with a one-line note while Weave is selected, rather than
silently ignoring a value the operator typed. The natural weave analog
(a pause every N alternations) invents semantics nobody asked for and is
left out.

## Reporting

`PackBlock` (`pkg/schedgen/common.go:224`) gains the wave list, because
in a weave `FirstMatch`/`LastMatch` describe a range that is not the
block's shape:

```go
type PackBlock struct {
    GroupID        int
    GroupName      string
    DivisionIDs    []int
    FirstMatch     int   // min(Waves), kept for compatibility
    LastMatch      int   // max(Waves)
    Waves          []int // every match number this pack occupies, ascending
    BreakBefore    int   // 0 in weave mode
    UngroupedWaves int
}
```

The game module's preview summary formats `Waves` as a compact list
(`1, 3, 5, 7`) and falls back to the dash form (`1–4`) when the list is
contiguous, so blocks read exactly as they do now and a weave reads as
what it is. The wave-cost line (`packCostLine`) and the `PackBlocks`
emptiness rule (`len(blocks) > 1 || blocks[0].GroupID != 0`, so an
unpacked event reports nothing) stay as they are.

**Break bands need no work.** `insertBreakBands` inserts a band wherever
the numbering skips, and a weave numbers densely, so a weave simply
renders no bands. If a weave ever does grow a gap, the band will appear
and be truthful.

The one genuine loss is legibility: with blocks, adjacency on the
schedule page tells you which pack you are looking at; with a weave it
does not. A pack name or a subtle tint per wave is worth considering,
but it needs a source for the label on the *display* side (the schedule
page reads placements, which carry no pack identity), so it is out of
the first cut. See Open questions.

## Clock and plates

Neither needs a change: both resolve the lowest non-terminal match from
`match_placements`, and a weave has no reserved numbers to step over.
The break-stepping already verified for blocks stays verified.

## Tests

`pkg/schedgen/packing_test.go`:

- `TestInterleave_WeaveGoldenUngrouped` — a single implicit block under
  weave mode is byte-identical to today's output (the regression bar);
- `TestInterleave_WeaveAlternatesWaves` — the motivating shape: 4-wave
  and 4-wave packs produce `U O U O U O U O`, 8 waves, every wave single-
  pack;
- `TestInterleave_WeaveUnequalPacksDoNotPad` — 4-wave and 2-wave packs
  produce `U O U O U U`, 6 waves, no idle wave introduced;
- `TestInterleave_WeaveOrderSelectsWhoLeads` — swapping `Order` swaps
  the leading pack and nothing else;
- `TestInterleave_WeaveNeverMixesAPack` — the legal cross-pack field
  combinations that blocks already refuse are still refused;
- `TestInterleave_WeaveWaveCountEqualsBlocks` — same partition, both
  layouts, identical wave counts (the cost claim, pinned);
- `TestInterleave_WeaveWavesListIsExact` — `PackBlock.Waves` matches the
  match numbers that block's teams actually occupy, for both layouts;
- `TestInterleave_WeaveMixedWidthsKeepSeatsUnique` — the mixed-width
  guarantee re-checked under weave.

`modules/game/packing_test.go`:

- the `pack_layout` form value reaches `generateDivisionSchedule` for
  both preview and accept, defaulting to blocks when absent;
- the preview summary renders `1, 3, 5, 7` for a weave and `1–4` for
  blocks;
- a weave preview and accept produce dense numbering and the schedule
  page renders no `schedule-break` row;
- the layout select renders both options and the choice survives the
  accept post's relative URL.

Full bar: `go build ./... && go test ./...`, plus all seven
`test_data/*.yml` fixtures lint clean (`go run . debug game lint <file>`
— positional arg, no `-f`).

## Commit order

1. `pkg/schedgen`: layout field on `Config`, weave branch in
   `interleave`, `PackBlock.Waves`, tests (golden test lands here,
   proving the default path is byte-identical);
2. `modules/game`: thread the form value, render the select, compact
   wave-list formatting, tests;
3. docs: AGENTS.md weave bullets under `#### Packing Groups`, and this
   file flipped from proposal to record.

## Live event status

The live database was **restored to its pre-application state** while
this is decided (`gameday.db.bak-live-20261129-002441` is the exact
before-image; pins, active phase and the operator's own phase-99 draft
proposal are all back, and Finals holds no placements). The empty
`pack_groups` / `pack_group_members` tables remain from the migration;
they are inert.

Re-applying, once a layout is chosen, is this recipe — and the two
gotchas found while doing it:

1. Create `UIL Finals` {UIL-L, UIL-M, UIL-S} and `Open Finals` {Open}
   in Team > Packing. In weave mode `BreakBefore` is unused.
2. For Open on the center field, pin **Field 2 → Open** (Fields UI,
   keeping UIL-M's pin) *and* narrow Open to Field 2 inside the
   `Open Finals` group. The pin alone lets the packer spread Open across
   both of its fields; the narrowing is what puts it on one.
3. The two-field pin makes every bracketized phase's preview warn *"a
   division in this bracketized phase is pinned to 2 fields (Field 1,
   Field 2)"* even when narrowing confines it to one — expected, but the
   operator will see it on every preview.
4. **Accepting a schedule makes that phase the active one** (pre-existing
   behavior in `uiViewPhaseScheduleAccept`, unrelated to packing): it
   clears the current active phase and activates the accepted one, which
   moves the clock, the scoreboard's active phase and the plates with it.

## Open questions

1. Unequal packs: exhaust-and-continue (recommended, no wasted match
   numbers) or pad with idle waves to keep alternation strict?
2. Should weave offer any pause concept at all, or is the answer always
   "pause the clock, not the schedule"?
3. Does the mode want a stored per-event default with a per-generation
   override, once the shape is trusted?
4. Should the schedule page and preview label which pack each wave is
   (column, tag, or tint)? Weave removes the adjacency cue that made
   blocks self-explanatory, and the display side would need pack
   identity alongside placements to answer it.
5. Both 2026-11-28 target shapes (Finals and Wildcard) were written as
   blocks. The Wildcard target — a UIL-{L,M} block then a two-field Open
   block — may want a different partition, or no packing at all, under a
   weave. Needs a fresh look at the real board.

## Implementation record (2026-11-29)

Landed as planned, with the open questions answered as follows.

- **Unequal packs: exhaust.** A short pack simply stops receiving waves
  and the long pack continues back-to-back (`U O U O U U`). No idle
  padding, no wasted match numbers.
- **Pause in weave: none.** `BreakBefore` is inert when weaving; every
  woven block reports `BreakBefore: 0` and the numbering stays dense.
  The select-teams help line and the preview's layout note say so rather
  than the schedule silently ignoring the authored break.
- **Pack labels: none this cut.** The preview stays round-major, so pack
  A's rows read 1,3,5,7 and pack B's 2,4,6,8 in the grid. Flattening the
  preview to play order is the accepted follow-up if the operator wants
  it.
- **Where the mode lives: per generation.** A `pack_layout` select
  (Blocks default / Weave) sits on the select-teams form, shown only
  when the event has packing groups and the phase is division aware. It
  travels through `generateDivisionSchedule` onto
  `Schedule.Config.PackLayout`; nothing new is stored, so re-generating
  is always free to change its mind.

Mechanically, `numberBlockWaves` replaces the single cursor: blocks
number contiguously as before, weave deals numbers round-robin across
the blocks' remaining waves. `PackBlock.Waves` becomes the authoritative
record of a block's numbers (min/max stay for compatibility), and every
consumer that counted waves or walked numbering ranges
(`flatMatchNumbers`, `packCostLine`, `packBlockSummary` in the game
module) reads `Waves`, because a woven block's min..max range spans other
blocks' numbers. The merged `Schedule.Rounds` walk stays block-major in
both layouts, so the placement-writing loop, accept, the schedule page
and the break-band logic are untouched; weave changed only which numbers
waves receive. A golden test still pins the ungrouped merge byte-for-
byte, and the blocks path is verified identical to the old cursor by the
existing packing tests running unchanged.

## Follow-up fix (2026-11-29): the woven preview read as blocks

The live phase-99 candidate was woven correctly (UIL 1,3,5,7; Open
2,4,6,8; no break), but the preview walked the block-major
`Schedule.Rounds`, so it listed UIL's rows then Open's, shaded each pack
a solid colour (shading keys on match-number parity), and stored and
showed Open's round as 2 (the index into the concatenated walk). The
operator read that as blocks with a break. Fixed by `PackBlock.Rounds`
plus `scheduleWaves` in the game module: the preview writes and renders
waves in play order with rounds counted per block, and band rows mark
reserved numbers in a blocks preview. The phase schedule page now also
shows the stored candidate as `(Proposed)` for the next phase up when it
has no schedule of its own, with an Accept form for schedulers, so a
proposal can be reviewed after leaving its preview. A candidate written
before the fix keeps its block-major rounds until it is regenerated.

## Review follow-ups (2026-11-29)

- **Break bands removed.** The band row marking reserved break numbers
  was inserted before the active phase's completed-match filter, so it
  floated alone at the top of the list once the matches around it were
  played. It was removed from the schedule page, the preview and
  `theme.css`; a reserved number now simply shows as a jump in the
  numbering.
- **Bracket warning follows the plan.** The Semifinal/Final/Wildcard
  multi-field warning now names the division and stays silent once the
  packing plan narrows it to one of its pinned fields.
- **Accept no longer resubmits `pack_layout`.** Accept only re-points the
  candidate's phase and never re-generates, so the field was misleading.
- **Teams with no division.** On a division-aware phase they are left
  out before generation and named in a preview warning. Previously they
  were dropped silently when they sorted last, and otherwise shifted the
  per-division team indices so validation failed with "team 0 does not
  appear in schedule".
