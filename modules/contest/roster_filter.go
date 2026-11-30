package contest

import (
	"net/url"
	"sort"
	"strconv"
	"strings"

	"github.com/gizmo-platform/gameday/modules/team"
)

// rosterFilter is the roster page's filter form: the same properties the
// team list filters by (search, division, region, participation role),
// read from the query string so a filtered roster is a shareable link.
// The role is the roster row's per-contest role, which is what the page
// shows, not the team row's own role.
type rosterFilter struct {
	Q          string
	DivisionID uint
	RegionID   uint
	Role       string
}

// parseRosterFilter reads the filter form. A non-numeric division or
// region is treated as no filter rather than matching nothing.
func parseRosterFilter(q url.Values) rosterFilter {
	f := rosterFilter{
		Q:    strings.TrimSpace(q.Get("q")),
		Role: strings.TrimSpace(q.Get("role")),
	}
	if v, err := strconv.ParseUint(q.Get("division_id"), 10, 64); err == nil {
		f.DivisionID = uint(v)
	}
	if v, err := strconv.ParseUint(q.Get("region_id"), 10, 64); err == nil {
		f.RegionID = uint(v)
	}
	return f
}

// Active reports whether any filter narrows the roster.
func (f rosterFilter) Active() bool {
	return f.Q != "" || f.DivisionID != 0 || f.RegionID != 0 || f.Role != ""
}

// matches reports whether a roster row passes every active filter. The
// search matches a substring of the team name (case-insensitively) or of
// its number, like the team list's name/number search. Role "Standard"
// matches rows with no role; any other role matches exactly, so a role
// stored verbatim from an import is still findable.
func (f rosterFilter) matches(row ContestRoster) bool {
	if f.Q != "" {
		q := strings.ToLower(f.Q)
		if !strings.Contains(strings.ToLower(row.Team.Name), q) &&
			!strings.Contains(strconv.Itoa(row.Team.Number), q) {
			return false
		}
	}
	if f.DivisionID != 0 && row.Team.DivisionID != f.DivisionID {
		return false
	}
	if f.RegionID != 0 && row.Team.RegionID != f.RegionID {
		return false
	}
	if f.Role != "" {
		want := team.ParticipationRole(f.Role)
		if f.Role == team.StandardRoleToken {
			want = ""
		}
		if row.Role != want {
			return false
		}
	}
	return true
}

// apply returns the rows that pass the filter, in their original order.
// The roster is one contest's teams, so it is filtered in memory after
// the single preloaded query rather than paged in SQL.
func (f rosterFilter) apply(rows []ContestRoster) []ContestRoster {
	if !f.Active() {
		return rows
	}
	out := make([]ContestRoster, 0, len(rows))
	for _, row := range rows {
		if f.matches(row) {
			out = append(out, row)
		}
	}
	return out
}

// rosterFilterOptions are the choices the roster's filter selects offer.
type rosterFilterOptions struct {
	Divisions []team.Division
	Regions   []team.Region
	Roles     []string
}

// rosterOptions builds the select choices from the whole roster (never
// the filtered rows, so narrowing one select does not empty the others).
// Divisions and regions are the ones the roster's teams belong to, sorted
// by name: a contest's roster spans a handful of each, and listing every
// division the cloud knows would offer choices that can only match
// nothing. Roles are Standard, then every registered role, then any
// unregistered role stored on a roster row.
func rosterOptions(rows []ContestRoster) rosterFilterOptions {
	divs := map[uint]team.Division{}
	regs := map[uint]team.Region{}
	stored := map[string]bool{}
	for _, row := range rows {
		if row.Team.DivisionID != 0 {
			divs[row.Team.DivisionID] = row.Team.Division
		}
		if row.Team.RegionID != 0 {
			regs[row.Team.RegionID] = row.Team.Region
		}
		if row.Role != "" {
			stored[string(row.Role)] = true
		}
	}

	var opts rosterFilterOptions
	for id, d := range divs {
		d.ID = id
		opts.Divisions = append(opts.Divisions, d)
	}
	sort.Slice(opts.Divisions, func(i, j int) bool { return opts.Divisions[i].Name < opts.Divisions[j].Name })
	for id, r := range regs {
		r.ID = id
		opts.Regions = append(opts.Regions, r)
	}
	sort.Slice(opts.Regions, func(i, j int) bool { return opts.Regions[i].Name < opts.Regions[j].Name })

	opts.Roles = []string{team.StandardRoleToken}
	for _, r := range team.ParticipationRoles() {
		opts.Roles = append(opts.Roles, string(r))
		delete(stored, string(r))
	}
	extra := make([]string, 0, len(stored))
	for r := range stored {
		extra = append(extra, r)
	}
	sort.Strings(extra)
	opts.Roles = append(opts.Roles, extra...)
	return opts
}
