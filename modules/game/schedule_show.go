package game

import (
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"github.com/gizmo-platform/gameday/modules/team"
)

// The grid schedule packs every match of a phase onto as few sheets as
// possible, so its cells are the most crowded text in the system.  What
// a cell says is therefore composable from the URL: ?show= takes any of
// the elements below, comma separated or repeated
// (?show=number,dn or ?show=number&show=dn).  Elements always render in
// the fixed order number, name, DN, joined by a middle dot, whatever
// order the URL names them in, so every printed grid reads the same.
// With no usable element the cell is the team name, exactly as before.

const (
	scheduleShowName   = "name"
	scheduleShowNumber = "number"
	scheduleShowDN     = "dn"
)

// scheduleShow is which elements a grid cell carries.
type scheduleShow struct {
	Name   bool
	Number bool
	DN     bool
}

// parseScheduleShow reads ?show=.  Tokens are case- and
// space-insensitive and unknown ones are ignored; naming nothing usable
// falls back to the name alone.
func parseScheduleShow(q url.Values) scheduleShow {
	var s scheduleShow
	for _, v := range q["show"] {
		for _, tok := range strings.Split(v, ",") {
			switch strings.ToLower(strings.TrimSpace(tok)) {
			case scheduleShowName:
				s.Name = true
			case scheduleShowNumber:
				s.Number = true
			case scheduleShowDN:
				s.DN = true
			}
		}
	}
	if !s.Name && !s.Number && !s.DN {
		s.Name = true
	}
	return s
}

// isDefault reports the historic cell: the team name alone.
func (s scheduleShow) isDefault() bool {
	return s.Name && !s.Number && !s.DN
}

// tokens is the canonical ?show= values for s, for re-emitting the
// choice (the CSV link, the checkbox form).
func (s scheduleShow) tokens() []string {
	var out []string
	if s.Number {
		out = append(out, scheduleShowNumber)
	}
	if s.Name {
		out = append(out, scheduleShowName)
	}
	if s.DN {
		out = append(out, scheduleShowDN)
	}
	return out
}

// label is one cell's text.  DN is the roster number of the driver up
// for that match, left off for a team with no roster.
func (s scheduleShow) label(t team.Team, dn int) string {
	parts := make([]string, 0, 3)
	if s.Number {
		parts = append(parts, strconv.Itoa(t.Number))
	}
	if s.Name {
		parts = append(parts, t.Name)
	}
	if s.DN && dn > 0 {
		parts = append(parts, fmt.Sprintf("D%d", dn))
	}
	return strings.Join(parts, " · ")
}

// applyScheduleShow fills every row's Labels from its placements.  The
// default leaves Labels nil, so the template (shared with the cloud)
// renders the name exactly as it always has.
func applyScheduleShow(rows []scheduleRow, s scheduleShow) {
	if s.isDefault() {
		return
	}
	for i := range rows {
		row := &rows[i]
		row.Labels = make(map[string]string, len(row.Placements))
		for key, t := range row.Placements {
			row.Labels[key] = s.label(t, row.Drivers[key])
		}
	}
}

// assignSlotDrivers sets each slot's driver number.  A slot's k is the
// count of the same team's slots in earlier matches of the phase, the
// same k the team sheets and queue plates use (see drivers.go).
func assignSlotDrivers(slots []scheduleSlot, a *driverAssigner) {
	if a == nil {
		return
	}
	order := make([]int, len(slots))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(i, j int) bool { return slots[order[i]].Match < slots[order[j]].Match })
	seen := make(map[uint]int)
	for _, i := range order {
		id := slots[i].Team.ID
		if d := a.driver(id, seen[id]); d != nil {
			slots[i].DN = d.Number
		}
		seen[id]++
	}
}
