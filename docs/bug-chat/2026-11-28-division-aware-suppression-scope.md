# Per-division suppression: one small division must not cancel a round

**Date:** 2026-11-28
**Area:** `modules/game` suppression (`when.go`, `schedule.go`,
`advancement.go`, select-teams page), `AUTHORING_GAMES.md`

## The defect

Operator report, verbatim: "I cannot generate the wildcard because the
button to generate it is being suppressed."

The phase row was there, its `Suppress` message was not, and the
**Generate Schedule** control was missing. Going around it was not
possible either: `whenGate` refused select-teams, preview and accept
with "phase is currently suppressed". The manual override was no help,
because that escape hatch belongs to the advancement-readiness gate, not
to suppression. There was no path to the round at all.

The rule behind it was wrong. For a division-aware phase, `whenStates`
and `whenGate` evaluated `Suppress` once per division and treated **any**
division answering "suppressed" as the whole phase being suppressed. Two
facts made that fire almost always:

- `whenDivisions` returns every division row the team module holds, and
  the team module **always seeds a static `Open` division**. On a site
  whose teams all carry a real division, `Open` has zero teams, so any
  `len(Roster) < N` condition holds for it immediately.
- Sizing conditions are the normal way to author a round: a wildcard
  that only exists once the field is big enough is `len(Roster) < 8`, and
  a per-division pass reads `Roster` as *that division's* teams.

So a 12-team division and a 5-team division together cancelled the
wildcard for everyone, and so did an untouched `Open` row.

The shape of the bug is the one recorded in
`2026-11-27-derived-source-suppression.md`: a verdict measured in one
field-wide context applied to a narrower one. That fix scoped
advancement filters to the division of the pass asking the question; the
phase-level gate above them still had **any-of** semantics, which is why
the wildcard stayed unreachable after that work landed.

## The rule

Suppression answers for the division it was measured on:

- A division whose `Suppress` condition holds **does not play the
  round**. Its teams are not offered in the team picker and appear in no
  generated schedule.
- Every other division plays normally, and the phase stays schedulable
  while at least one division is unsuppressed.
- The phase itself is withheld — button hidden, actions refused — only
  once the condition holds for **every** division, because that is the
  only case in which there is genuinely nothing left to schedule.
- A non-division-aware phase is measured once against the whole field,
  exactly as before, and cannot tell the difference.

## Implementation

`when.go`:

- `phaseSuppression` — one phase's verdict: the set of suppressed
  divisions (the empty string being the whole field), `fully` (the set
  covers every division the phase runs on), and the configured
  `SuppressMsg`. Its methods own the phrasing: `note()` for the phase
  row (the message alone when fully suppressed, `Beta, Open: <msg>` while
  partial), `noteFor(division)` for one skipped division, `reason()` for
  the message with a "this round does not run" fallback, `names()` sorted
  for logs.
- `m.suppressionSnapshot(ctx)` — phase rows plus completion states in one
  load, so a gate and the scheduling that follows it measure the same
  state.
- `m.phaseSuppression(...)` — evaluates `whenSuppressed` for every
  division `whenDivisions` names; a phase with no `Suppress` short
  circuits.
- `whenStates` now reports `active = !fully` and puts `note()` in the
  message slot, which `phases.p2` renders regardless of whether the
  button is present. A partially suppressed round therefore keeps its
  control and grows a help line naming the divisions that sit it out.
- `whenGate` returns `(bool, phaseSuppression)` and blocks only on
  `fully`. The verdict travels to the caller rather than being
  recomputed downstream.
- `teamsExcludingSuppressedDivisions(teams, sup)` drops the out
  divisions' teams by `Division.Name`, and is a no-op when nothing is
  suppressed.

`schedule.go` — the verdict is applied at the three places that build a
schedule, so the pages and the generator agree:

- select-teams feeds the pruned list to the picker, to the match-width
  options and to `runAdvancementFilters`, and renders an info
  notification listing the skipped divisions (`suppressedDivisions`).
- preview prunes **before** `schedgen.Config.Teams`, so the team count,
  the per-team round counts and `Validate()` cover only teams that
  actually play. Both the picker and the preview list are filtered, since
  the preview's teams come back from the form.
- accept needs no pruning of its own: it stores what preview generated.

`advancement.go` — `phaseSchedulable` evaluates the phase's own
suppression once up front and skips entire suppressed divisions when it
asks "does this filter run anywhere?". A filter that would only be needed
in a division that is not playing the round cannot demand its source or
block the phase.

## What did not change

- Non-division-aware phases: one measurement, same verdict, no new
  queries.
- Derived source suppression, `When` semantics, and the manual
  `override` escape hatch for the readiness gate.
- A fully suppressed phase is still refused server-side, so the
  suppression cannot be bypassed by posting directly, and an expression
  that errors is still treated as an error rather than as permission.

## Consequence for authoring

`AUTHORING_GAMES.md` replaces the any-of sentence. The new guidance: a
per-division condition means "that division skips this round", and it is
not a way to switch a round off for everybody — for that, write a
whole-field condition. `SuppressMsg` is now worth filling in even for
phases that usually run, because while only some divisions are suppressed
its text appears on the phase row prefixed by their names.

## Follow-up

`lint_simulate.go` forces `DivisionAware: false` and measures suppression
only for `division == ""`, so the size-sweep simulation cannot see this
class. Sweeping per division (seeding the field with several divisions of
uneven size) would exercise `phaseSuppression` and catch an authoring
condition that strands a division rather than the field.
