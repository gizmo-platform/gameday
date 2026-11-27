# Schedules strand teams on one field and stack them back-to-back

**Date:** 2026-11-27
**Area:** `pkg/schedgen` annealer cost, baked artifact archive, `modules/game` schedule preview

## The complaint

A regional ran 32 teams / 2 fields / 4 positions / 8 rounds and reported:

- one team played **all 8 of its matches on the same field**;
- several teams were scheduled for **back-to-back matches** (the very next
  match slot, so no time to pit), and one team had it happen twice;
- **regenerating the schedule changed nothing** but which team sat in which
  slot.

## Why regenerating changed nothing

That shape is served by a baked artifact
(`pkg/schedgen/baked/teams32-fields2-positions4-rounds8.yml`). `LookupBaked`
hits on exact (teams, fields, positions) plus a round cap, and `Materialize`
applies a fresh random team labeling to the stored design. So each
regeneration *looked* different and was structurally identical — the complaint
was about the design, and the design was checked into the archive.

The practical consequence: fixing the objective is only half the work. The
archive has to be re-baked (`bake schedules --force`) **and** the binary
rebuilt, because the artifacts are embedded via `embed.FS`. A site running an
older binary keeps the old designs no matter what the source tree says.

## Why the objective could not see either defect

Both defects were cheaper than the thing they were traded for.

- **Back-to-backs were profitable.** The replay term charges the shortfall
  below one round of spacing at ×200, which values a collapsed gap at roughly
  1000. An avoided rematch costs ×1200. So whenever the search could trade a
  team's pit time for a rematch, it did, every time.
- **Field camping was nearly free.** The location term counts per-(team,
  `field`, `position`) seat usage at ×50. A team that never leaves one field
  is spread over that field's 4 positions, so its usage vector looks almost
  like a team that rotates: the whole defect cost a few hundred. Nothing in
  the cost function distinguished "evenly distributed across the fields" from
  "camping", because no metric measured it either.

## The fix

Two weighted terms added to `anneal.go`'s cost, ordered so the fairness floors
outrank matchup quality — pit time first, then field equity, then opponents:

| Term | Weight | Charged on |
|------|--------|------------|
| Back-to-back play (next match inside `minMatchGap` = 2 slots) | ×30000 (`anneal.go:232`) | once per offending pair of appearances |
| Field imbalance (spread between a team's busiest and quietest field) | ×20000 (`anneal.go:242`) | `(spread−1)²`, per team |
| Replay shortfall below one round of spacing | ×200 | shortfall² |
| Distinct-opponent shortfall | ×1200 | shortfall² |
| Per-(team, location) usage | ×50 | usage² |

`gapFloor()` (`anneal.go:326`) drops the back-to-back floor when a round has
fewer than `minMatchGap + 1` waves. With two waves the only way for a team to
never land in the next slot is to stay in one wave for the entire schedule,
which is precisely the camping the field term exists to remove; the floor is
dropped there and the replay term keeps working on spacing.

The field term is charged on the *spread* between a team's busiest and
quietest field rather than on deviation from a target, so a round count that
does not divide evenly across the fields is not punished for the remainder,
and a one-field event scores zero by construction.

## Making it visible

Both defects were invisible before the complaint because neither the schedule
metrics nor the preview page measured them; "Closest Replay: 1" was on screen
and meant nothing an operator could act on.

- `Schedule.ConsecutiveSlots` and `Schedule.WorstFieldSpread` (`common.go:159`,
  computed in `score.go:86` and `score.go:150`).
- The schedule preview page renders them in a **Fairness** table beside
  Diversity, so an operator sees them before accepting a schedule.
- Every baked artifact header records `consecutive_slots` and
  `worst_field_spread` (`baked.go:75`), deliberately **not** `omitempty`, so a
  header without the keys identifies a pre-fairness design. Both numbers are
  relabeling-invariant, so they are exactly what any event of that shape gets.
- `bake schedules` prints them per shape; `bake schedule` prints a `Fairness:`
  line (`internal/cmd/bake_schedule.go:86`).

One honesty rule in the metrics: `ConsecutiveSlots` stays 0 for a shape that
runs one wave per round (there every team *is* in the next slot by
construction, and a probe measured a meaningless 48 on a 12/3/4 shape), and
`WorstFieldSpread` stays 0 for a one-field event.

## Measured effect

The complaint shape (32 / 2 fields / 4 positions / 8 rounds), same 5M
iteration bake budget:

| | back-to-backs | worst field spread | worst position diversity | worst opponent diversity | closest replay |
|---|---|---|---|---|---|
| archived design | 8 | 8 (one team never left its field) | 4 | 22 | 1 |
| re-annealed | **0** | **0** (every team exactly 4 matches per field) | **8** (every team on every seat once) | 21 | 2 |

Across the whole re-baked archive (all 333 artifacts, old grids and new grids
scored with the same metric):

| Metric | Improved | Slightly worse | Total |
|---|---|---|---|
| Consecutive slots (lower better) | 75 shapes | 7 shapes, +1 to +5 | 478 → 224 |
| Worst field spread (lower better) | 186 shapes | 0 shapes | 902 → 277 |
| Worst location diversity (higher better) | 128 shapes | 7 shapes, −1 | 1623 → 1820 |
| Worst competitor diversity (higher better) | 9 shapes | 55 shapes, −1 | 5792 → 5738 |
| Closest replay (higher better) | 93 shapes | 71 shapes, −1 | 1248 → 1271 |

## What stays imperfect

- **Two waves a round cannot promise both properties.** The seven shapes whose
  back-to-back count went up are all of them (`teams12/14/16` / 2 fields / 8
  seats, 2 waves), where the floor is dropped: the field term wins and buys
  the even split with a handful of back-to-backs. Example: 14 / 2 fields /
  rounds 7 went from spread 5 + 11 back-to-backs to spread 1 + 16
  back-to-backs. Extra search budget does not change this: the same shapes
  re-baked at 20M iterations land in the same place, so the objective, not the
  budget, is the binding constraint.
- **A full round of rest between every appearance is not attainable** at these
  wave counts; the gap floor is 2 slots, not a round.
- Small shapes give up about one opponent of competitor diversity (55 shapes,
  −1) and a few give up one point of replay distance in exchange for the
  fairness gains. Opponent diversity remains at the theoretical maximum on the
  shapes where it was.
