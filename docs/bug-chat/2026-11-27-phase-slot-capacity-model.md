# Phase slot capacity: the authoring-model gap behind suppression and advancement

**Date:** 2026-11-27
**Area:** `modules/game` advancement authoring (`Suppress`, `When`,
`SliceExpr`, `AdvancementFilters`), `modules/game/lint.go`

## The defect (in the authoring model, not the engine)

A phase whose entrants come from several feeders — the byte2bite Wildcard is
the canonical case — has no place in the schema to state *how many teams it
should hold*. Capacity exists only implicitly, as the sum of each feeder's
`SliceExpr`, and "should this phase run at all" exists only as a hand-guessed
`Suppress` expression. The rules binder says "seven wildcard places" (fourteen
above 32 teams); the game file can only encode that as three independent
numbers that the author must keep synced by hand:

1. **The `Suppress` guess.** `Suppress: "len(Roster) < 8"` is a threshold the
   author picked to mean "too few teams for this round to be worth playing".
   It is not derived from anything; it is a second statement of the capacity
   arithmetic in a different form, in a phase that never sees its own feeders'
   slices.
2. **The `SliceExpr` seat counts.** Each feeder carves its share with its own
   expression (`"len(Roster)>32 ? 14 : 7"`, `"len(Roster)>32 ? 8 : 4"`).
   Nobody checks that the feeders' supply matches the seats the phase was
   designed for at any team count.
3. **The mirror `When`.** Every downstream consumer of a suppressible phase
   must repeat the suppression condition as a `When` on the filter that reads
   it (the Semifinals' `WildcardWinner` filter carries
   `When: "len(Roster) >= 8"` — a byte-level mirror of Wildcard's
   `Suppress`). Forget it and the consumer is gated on a phase that can never
   complete.

All three are evaluated separately, at different times, against different
data. Nothing in the system ties them together, so they drift.

## Reproduction: the exactly-8 degenerate wildcard

With `test_data/byte2bite.yml` at exactly 8 teams:

- Semifinals' `TopSeeding` takes the top 7 (`SliceExpr: 7`).
- Wildcard's `Suppress: "len(Roster) < 8"` is **false** at 8 — the phase
  looks runnable.
- Its exclude feeder removes the 7 semifinalists from the 8-team board; the
  `TopRemainingNotebooks` feeder (slice 4) then finds exactly **1** candidate.
- The operator is invited to schedule, run, and score a one-team wildcard
  round.

The threshold is wrong, but not in a way any expression could have caught:
the phase's own `Suppress` cannot see that at N=8 its feeders yield one
entrant. The condition that actually matters — "the feeders cannot fill this
round" — is a property of the feeders, which `Suppress` has no access to.

The same desync produces the harder failure mode, the **wedge**: when a
source phase *is* suppressed and a consumer's filter lacks the mirror `When`,
the consumer is gated on "Wildcard must be complete and frozen first" with no
escape — a live version happened when a small division's roster size
suppressed the Wildcard and the Semifinals became unschedulable.

## The end state: a slot/capacity model

The structural fix is to let the phase declare its capacity and invert the
feeder relationship from *push-extract* to *pull-fill*:

- **`Slots: N` on the phase.** The schema states the round's capacity once
  (with an expression form for the `>32` style branch), replacing the sum of
  slices as the source of truth.
- **Feeders fill, in order.** Filter order becomes priority order: each
  feeder offers candidates up to its share, and the phase stops at `Slots`.
  A feeder's slice expresses "how much of me is available", not "how big the
  round is".
- **Dead-feeder pruning.** A feeder whose source phase is suppressed (or
  whose pool is empty) simply contributes nothing. No mirror `When`, no
  readiness block — the phase just fills from the feeders that do run.
- **Backfill.** When an early feeder supplies less than its share, later
  feeders backfill the remaining slots automatically.
- **Sum validation.** Lint can then *derive* the facts the author currently
  guesses: the team counts at which the feeders cannot fill `Slots` (the
  exactly-8 class), counts at which any phase can receive zero entrants, and
  `Suppress` thresholds that contradict the capacity arithmetic.
- Phase existence becomes derivable: a phase with no candidates from any
  feeder does not run, and the readiness graph follows mechanically.

## Why this is deferred

The blast radius is schema + engine + docs at once:

- **Schema**: a new `GamePhase` field with YAML/cloud-export/import round-trip
  and an expression form for branchy capacities.
- **Engine**: the advancement semantics move from extract-with-slices to
  fill-to-capacity, touching `runAdvancementFilters`, the readiness gate
  (`phaseSchedulable`), the select-teams flow, `phaseSequence`, and the
  division-aware interactions — i.e. exactly the code paths that were under
  active bug-fixing this month.
- **Rules in the loop**: the 7-vs-14 seat counts are verbatim rulebook text.
  Changing *how* seats are expressed means the rules binder changes wording
  too; that is a rules-committee decision, not a gameday patch.
- **Migration**: byte2bite and every game file in the wild must keep
  producing identical advancement under the new model, which is only
  verifiable after the simulation tooling below exists.

## Interim mitigations (shipped)

- **Derived source suppression**
  (`docs/bug-chat/2026-11-27-derived-source-suppression.md`): a filter whose
  `SelectFrom` source is suppressed for a division is skipped, so knob 3 (the
  mirror `When`) is now mechanical for the suppression case.
- **Lint simulation** (`gameday debug game lint`): sweeps candidate team
  sizes through a throwaway database and reports the degenerate rounds
  (exactly-one entrant — the exactly-8 case) and wedges as lint findings, so
  drift between knobs 1 and 2 surfaces at authoring time instead of event
  day.
- **Rulebook ownership of thresholds**: minimum viable round size is a rules
  decision. Once lint names the exact sizes where a round degenerates, the
  rules binder sets the `Suppress` threshold (e.g. `< 9`) and gameday keeps
  it honest.
