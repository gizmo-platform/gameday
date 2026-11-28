# Derived source suppression: filters inherit their source's suppression

**Date:** 2026-11-27
**Area:** `modules/game` advancement (`advancement.go`, `schedule.go`,
select-teams page), `AUTHORING_GAMES.md`

## The defect

Suppression stopped at the phase boundary. A suppressed phase never
generates a schedule — but everything downstream that reads from it kept
demanding it. `phaseSchedulable` required every filter's source to be
"complete and frozen", and a suppressed phase can never complete, so one
suppressed Wildcard held the Semifinals unschedulable forever unless the
author **manually mirrored** the source's `Suppress` expression into a
`When` on every consumer filter (`Suppress: "len(Roster) < 8"` paired
with `When: "len(Roster) >= 8"`).

Two failure modes followed from that:

- **The wedge.** A forgotten mirror `When` wedges the downstream phase:
  the readiness gate blocks with "Wildcard must be complete and frozen
  first" and there is no way through except the manual override. This
  happened on a live database when one small division's roster size
  suppressed the Wildcard.
- **The sync burden.** Every mirror is a second copy of the rule that
  must stay textually in sync forever (the division-aware roster
  semantics made the copies even easier to get wrong). It is knob
  number three of the three-hand-synced-knobs problem recorded in
  `2026-11-27-phase-slot-capacity-model.md`.

## The rule

A filter whose `SelectFrom` source phase is suppressed **for the
division being scheduled** is skipped, exactly as a filter whose `When`
evaluates false is skipped:

- it is not applied (no `Apply` call, no candidates added or removed, no
  determinations emitted);
- it is not *required* by readiness, so it never blocks the consumer's
  Generate Schedule control or its server-side gate.

The source's suppression is evaluated with the same `whenSuppressed`
call the phase list uses, but scoped to the division of the pass asking:
a division pass reads the source's board already pruned to that
division, so the verdict it acts on is measured against the same field
it would select from. For readiness, a filter is required when it would
run for **at least one** division, mirroring the existing per-division
When semantics.

## Implementation

`advancement.go`:

- `sourceSuppressed(ctx, phases, phaseComplete, teams, division,
  selectFrom) (bool, string, error)` — one source's verdict plus its
  `SuppressMsg`. Never suppressed for: `selectFrom` 0 (roster-sourced),
  a source not in the phase list, or a source with no `Suppress`.
  Evaluation errors propagate: an unmeasurable suppression is not an
  ignorable one.
- `suppressedFilterSources(ctx, phase, phases, phaseComplete, teams,
  division) (map[uint]string, error)` — per distinct non-zero
  `SelectFrom` target of the phase's filters; the map holds **only**
  suppressed targets, keyed by source ID with the message as value.
- `runAdvancementFilters` computes the map once per pass and skips a
  filter whose source is in it, after the existing `When` check.
- `phaseSchedulable`'s requiredness loop now asks both questions for
  every division: `When` satisfied **and** source not suppressed. The
  filter is required only if some division answers yes to both; an
  unsatisfied `When` or a suppressed source means it skips the source
  completeness demand and the `CanRun` probe like any skipped filter.

`schedule.go` + `schedule_select_teams.p2`: the select-teams handler
collects per-division notes ("Wildcard is suppressed for UIL-S: Fewer
than 8 teams: no wildcard round") and renders them in an info
notification, so a derived skip is visible on the page rather than a
silent absence of candidates.

## What did not change

- `filterWhenSatisfied` stays pure `When` — derived suppression lives
  in the schedulability loop and the filter loop, not in the `When`
  evaluator.
- `whenStates`/`whenGate` (the phase-level suppression display and
  enforcement) are untouched; an explicit `When` is still evaluated and
  honored for any *other* gating purpose. `When: true` cannot resurrect
  a filter on a suppressed source — the fallback double-advance guard
  (`When: <complement>` on a fallback filter) remains the author's
  tool, and that `When` gates something real (don't advance twice while
  the source runs), so it survives unchanged.
- A source with no `Suppress` expression behaves byte-identically: one
  in-memory check, zero added queries.
- `test_data/byte2bite.yml` keeps its mirror `When`; both paths
  (mirror and derived) agree, and the 6/10/40-team phase-flow tests pass
  either way. New game files can drop the mirror.

## Consequence for authoring

The pairing rule in `AUTHORING_GAMES.md` ("any later filter that reads
from a suppressed phase must also be gated off with a matching `When`")
is replaced: consumers need nothing; only fallback filters keep a
`When`, and it now expresses the routing decision ("take the seeding
path only when the semifinals are off"), not a mirror. The residual
class this feature cannot see — a phase that is *not* suppressed but
whose feeders nevertheless produce one (or zero) entrants at some team
count — is the lint simulation's job
(`2026-11-27-phase-slot-capacity-model.md`, interim mitigations).
