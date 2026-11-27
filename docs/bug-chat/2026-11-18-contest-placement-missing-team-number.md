# Cloud schedule detail shows team number 0

**Date:** 2026-11-18
**Area:** `pkg/cloud` push wire, `modules/game` export/push/cloud-schedules

## The defect

The cloud push wire never carries a team's **number**. `cloud.ContestPlacement`
(`pkg/cloud/scores.go:36`) has `TeamID` and `TeamName` and nothing else; the
onsite export fills them from the placement's team (`modules/game/export.go:94`)
and the cloud upload handler stores them verbatim
(`modules/game/push.go:155`).

`TeamID` is the *site-local* database ID, which is meaningless on the cloud, so
the cloud Schedule Detail page cannot resolve it against anything real. It
fabricates a stand-in instead: `team.Team{ID: p.TeamID, Name: p.TeamName}`
(`modules/game/cloud_schedules.go:145`). That synthesized struct has a zero
`Number`, and every template path that prints the team's number — schedule
cells, scorecard headers — renders **0**. Onsite pages are unaffected because
they join real `Team` rows.

Any consumer that identifies teams by number (which is how event staff
actually identify teams) gets garbage from the cloud side. Considered
release-blocking for the cloud Schedules/Scorecards screens.

## The resolution (proposed, not yet implemented)

Put the number on the wire and stop trusting IDs across the boundary:

- Add `TeamNumber` to `cloud.ContestPlacement` (`pkg/cloud/scores.go`),
  populated in `ExportContestData` from `p.Team.Number`.
- Store it on `CloudMatchPlacement` so re-push refreshes it via the existing
  upsert `DoUpdates`.
- On the cloud, resolve display teams by number (and carry the number directly
  into the synthesized `MatchInfo`/schedule structs) instead of fabricating
  `team.Team{ID, Name}` with a zero number.

Old onsite servers pushing without the field decode as an empty number, so the
change is wire-compatible in both directions; the cloud can fall back to the
current name-only rendering until sites rebuild.

**Out of scope for participation roles**: the ParticipationRole feature
(`modules/team/roles.go`, the `ParticipationRole` advancement filter) tags
teams onsite and in the contest roster; roles travel on the roster *pull* wire
(`cloud.TeamInfo.Role`) but deliberately never on the scores *push* wire. This
defect is pre-existing and independent.
