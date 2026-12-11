package cloud

import (
	"context"
	"fmt"
	"net/http"
)

// contestScoresPath is the public endpoint on a cloud instance that
// stores a site's schedule and scorecard data for one contest. The
// contest ID in the URL is authoritative; the body is a bare array of
// ContestPlacement rows.
func contestScoresPath(contestID uint) string {
	return fmt.Sprintf("/ui/mod/game/cloud/contests/%d/scores", contestID)
}

// ContestScorecardValue is a single scorecard element value for a
// placement in a contest data push.
type ContestScorecardValue struct {
	Element string `json:"element"`
	Value   int    `json:"value"`
}

// ContestPlacement is a portable, DB-ID-free representation of a
// single match placement with its score and scorecard values. It is
// the unit of the contest data push: everything the cloud stores for
// a site's schedule and scorecards, keyed by the contest ID. State is
// a plain uint because the wire type cannot reference the game
// module's MatchState enum. FieldName carries the site's name for the
// field, since fields are created per site and the cloud cannot name
// them from the ID; it is omitted by older senders. PhaseName carries
// the site's name for the phase for the same reason: the phase ID is
// the site's own, and the cloud's game design may number its phases
// differently (a site that adds a Showcase ahead of Seeding shifts
// every later ID). It too is omitted by older senders.
type ContestPlacement struct {
	Round      int                     `json:"round"`
	Match      int                     `json:"match"`
	PhaseID    uint                    `json:"phase_id"`
	PhaseName  string                  `json:"phase_name,omitempty"`
	TeamID     uint                    `json:"team_id"`
	TeamName   string                  `json:"team_name"`
	FieldID    uint                    `json:"field_id"`
	FieldName  string                  `json:"field_name,omitempty"`
	PositionID uint                    `json:"position_id"`
	State      uint                    `json:"state"`
	Score      int                     `json:"score"`
	Values     []ContestScorecardValue `json:"values"`
}

// PushContestData sends a site's schedule and scorecard data for one
// contest to the cloud instance, which replaces the stored data for
// that contest. The JSON body is gzip-compressed (see
// WithRequestCompression); the cloud endpoint accepts compressed and
// uncompressed payloads alike.
func (c *Client) PushContestData(ctx context.Context, contestID uint, placements []ContestPlacement) error {
	return c.DoJSON(ctx, http.MethodPost, contestScoresPath(contestID), nil, placements, nil)
}
