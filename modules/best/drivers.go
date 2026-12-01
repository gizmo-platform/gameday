package best

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/flosch/pongo2/v6"
	"github.com/go-chi/chi/v5"
	"gorm.io/gorm"

	"github.com/gizmo-platform/gameday/modules"
	"github.com/gizmo-platform/gameday/modules/game"
	"github.com/gizmo-platform/gameday/modules/team"
)

// BEST teams field a roster of drivers who take turns at the controls
// in roster order, a rotation that carries on from one phase to the
// next.  Gameday only needs each driver's roster number to say who is
// up, but a row is kept per driver (rather than a count per team) so a
// driver can carry a name for display; an unnamed driver displays as
// "Driver #N".

const (
	// maxDrivers bounds a team's roster.  Real rosters are a handful
	// of students; the cap only guards the quick-set form against a
	// typo creating hundreds of rows.
	maxDrivers = 10

	// defaultDrivers is the roster a team has until someone edits it.
	// A team with no stored rows is read as drivers 1..defaultDrivers,
	// unnamed, so every team (including ones imported later) rotates
	// from the moment the module loads.  The rows are only written when
	// the roster is first edited.
	defaultDrivers = 5

	// minDrivers is the smallest roster a team can be given.  Zero is
	// not allowed: with no rows meaning "the default", a count of zero
	// would silently turn back into five.
	minDrivers = 1

	// maxDriverNameLen bounds a driver's name in runes, so a pasted
	// paragraph cannot blow out a printed sheet.
	maxDriverNameLen = 64
)

// TeamDriver is one driver on a team's roster.  Number is the driver's
// wristband number: it is permanent, so no edit ever renumbers a
// driver, and Add never reuses a number.  The rotation steps through
// the active drivers in number order; an Inactive driver keeps their
// row and number and is skipped from the match the deactivation takes
// effect from (see rotation.go).
// Name is optional and stored blank when not supplied: the "Driver #N"
// fallback is computed at display time, never stored, so it always
// follows the number.
type TeamDriver struct {
	ID     uint
	TeamID uint `gorm:"uniqueIndex:idx_best_team_driver,composite"`
	Number int  `gorm:"uniqueIndex:idx_best_team_driver,composite"`
	Name   string

	Inactive bool
}

func (TeamDriver) TableName() string {
	return "best_team_drivers"
}

// DisplayName is the driver's supplied name, or "Driver #N" when none
// was given.
func (d TeamDriver) DisplayName() string {
	return modules.DriverDisplayName(d.Number, strings.TrimSpace(d.Name))
}

// Placeholder is the name an unnamed driver displays as, for the
// editor's input placeholder.
func (d TeamDriver) Placeholder() string {
	return modules.DriverDisplayName(d.Number, "")
}

// defaultRoster is a team's roster before it is edited: drivers
// 1..defaultDrivers, unnamed and not yet stored (ID 0).
func defaultRoster(teamID uint) []TeamDriver {
	out := make([]TeamDriver, 0, defaultDrivers)
	for k := 1; k <= defaultDrivers; k++ {
		out = append(out, TeamDriver{TeamID: teamID, Number: k})
	}
	return out
}

// driverRoster serves the BEST rosters to other modules through the
// modules.DriverRoster capability.
type driverRoster struct {
	m *Module
}

// TeamDrivers implements modules.DriverRoster: every team's active
// drivers in rotation (number) order, the default roster for a team
// whose roster was never edited.  Inactive drivers are left out: this
// is the live rotation.
func (r driverRoster) TeamDrivers(ctx context.Context) (map[uint][]modules.Driver, error) {
	if r.m == nil || r.m.db == nil {
		return nil, nil
	}
	rows, err := gorm.G[TeamDriver](r.m.db.DB).Order("team_id ASC, number ASC").Find(ctx)
	if err != nil {
		return nil, err
	}
	teams, err := gorm.G[team.Team](r.m.db.DB).Find(ctx)
	if err != nil {
		return nil, err
	}
	stored := make(map[uint]bool)
	for _, d := range rows {
		stored[d.TeamID] = true
	}
	for _, t := range teams {
		if !stored[t.ID] {
			rows = append(rows, defaultRoster(t.ID)...)
		}
	}

	out := make(map[uint][]modules.Driver)
	for _, d := range rows {
		if d.Inactive {
			continue
		}
		name := strings.TrimSpace(d.Name)
		out[d.TeamID] = append(out[d.TeamID], modules.Driver{
			Number: d.Number,
			Name:   modules.DriverDisplayName(d.Number, name),
			Named:  name != "",
		})
	}
	return out, nil
}

// teamDrivers loads one team's roster in number order, or the default
// roster when it was never edited.
func (m *Module) teamDrivers(ctx context.Context, teamID uint) ([]TeamDriver, error) {
	ds, err := gorm.G[TeamDriver](m.db.DB).
		Where("team_id = ?", teamID).
		Order("number ASC").
		Find(ctx)
	if err != nil || len(ds) > 0 {
		return ds, err
	}
	return defaultRoster(teamID), nil
}

// storedRoster loads a team's stored roster inside tx, first writing
// the default roster if the team has none, so an edit always starts
// from the roster the team was shown.
func storedRoster(ctx context.Context, tx *gorm.DB, teamID uint) ([]TeamDriver, error) {
	var ds []TeamDriver
	if err := tx.WithContext(ctx).Where("team_id = ?", teamID).Order("number ASC").Find(&ds).Error; err != nil {
		return nil, err
	}
	if len(ds) > 0 {
		return ds, nil
	}
	ds = defaultRoster(teamID)
	if err := tx.WithContext(ctx).Create(&ds).Error; err != nil {
		return nil, err
	}
	return ds, nil
}

// setDriverCount makes a team's roster exactly drivers 1..n (clamped
// to minDrivers..maxDrivers), effective now: numbers above n are
// deleted, missing ones created unnamed, surviving names kept, and the
// rotation anchored so it carries on from the driver who was due.
func (m *Module) setDriverCount(ctx context.Context, teamID uint, n int) error {
	now, err := m.rotationNow(ctx, teamID)
	if err != nil {
		return err
	}
	return m.editRoster(ctx, teamID, now, countEdit(ctx, teamID, n))
}

func clampDriverCount(n int) int {
	if n < minDrivers {
		return minDrivers
	}
	if n > maxDrivers {
		return maxDrivers
	}
	return n
}

// cleanDriverName trims a submitted name and bounds its length.
func cleanDriverName(s string) string {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) > maxDriverNameLen {
		s = strings.TrimSpace(string([]rune(s)[:maxDriverNameLen]))
	}
	return s
}

// driverListRow is one team on the roster list page.
type driverListRow struct {
	Team    team.Team
	Drivers []TeamDriver
	Saved   bool
}

// Names is the roster's display names, in rotation order.
func (r driverListRow) Names() string {
	names := make([]string, 0, len(r.Drivers))
	for _, d := range r.Drivers {
		n := d.DisplayName()
		if d.Inactive {
			n += " (inactive)"
		}
		names = append(names, n)
	}
	return strings.Join(names, ", ")
}

func rosterOrDefault(ds []TeamDriver, teamID uint) []TeamDriver {
	if len(ds) > 0 {
		return ds
	}
	return defaultRoster(teamID)
}

// uiViewDrivers lists every enabled team with its driver count and
// roster, with an inline form to set the count.
func (m *Module) uiViewDrivers(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	teams, err := gorm.G[team.Team](m.db.DB).
		Preload("Division", nil).
		Where("disabled = ?", false).
		Order("number ASC").
		Find(ctx)
	if err != nil {
		m.internalError(w, r, err)
		return
	}
	drivers, err := gorm.G[TeamDriver](m.db.DB).Order("team_id ASC, number ASC").Find(ctx)
	if err != nil {
		m.internalError(w, r, err)
		return
	}
	byTeam := make(map[uint][]TeamDriver)
	for _, d := range drivers {
		byTeam[d.TeamID] = append(byTeam[d.TeamID], d)
	}

	saved := m.ws.StrToUint(r.URL.Query().Get("saved"))
	rows := make([]driverListRow, 0, len(teams))
	for _, t := range teams {
		rows = append(rows, driverListRow{
			Team:    t,
			Drivers: rosterOrDefault(byTeam[t.ID], t.ID),
			Saved:   saved != 0 && saved == t.ID,
		})
	}

	m.ws.DoTemplate(w, r, "views/best/drivers.p2", pongo2.Context{
		"rows":       rows,
		"maxDrivers": maxDrivers,
		"basePath":   path.Join(m.basePath, "drivers"),
	})
}

// driverTeam resolves the {team_id} URL parameter to a team.
func (m *Module) driverTeam(r *http.Request) (team.Team, error) {
	id := m.ws.StrToUint(chi.URLParam(r, "team_id"))
	if id == 0 {
		return team.Team{}, fmt.Errorf("unknown team %q", chi.URLParam(r, "team_id"))
	}
	t, err := gorm.G[team.Team](m.db.DB).Where("id = ?", id).First(r.Context())
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return team.Team{}, fmt.Errorf("unknown team %q", chi.URLParam(r, "team_id"))
	}
	return t, err
}

// uiViewDriversSetCount sets a team's driver count from the list page.
func (m *Module) uiViewDriversSetCount(w http.ResponseWriter, r *http.Request) {
	t, err := m.driverTeam(r)
	if err != nil {
		m.internalError(w, r, err)
		return
	}
	raw := strings.TrimSpace(r.FormValue("count"))
	n, err := strconv.Atoi(raw)
	if err != nil {
		m.internalError(w, r, fmt.Errorf("driver count %q is not a number", raw))
		return
	}
	if err := m.setDriverCount(r.Context(), t.ID, n); err != nil {
		m.internalError(w, r, err)
		return
	}
	http.Redirect(w, r, path.Join(m.basePath, "drivers")+"?saved="+strconv.FormatUint(uint64(t.ID), 10), http.StatusSeeOther)
}

// uiViewDriversTeam renders one team's roster for naming its drivers.
func (m *Module) uiViewDriversTeam(w http.ResponseWriter, r *http.Request) {
	t, err := m.driverTeam(r)
	if err != nil {
		m.internalError(w, r, err)
		return
	}
	ctx := r.Context()
	drivers, err := m.teamDrivers(ctx, t.ID)
	if err != nil {
		m.internalError(w, r, err)
		return
	}
	slots, err := m.rotationSlots(ctx, t.ID)
	if err != nil {
		m.internalError(w, r, err)
		return
	}
	nextUp, err := m.nextUp(ctx, t.ID, slots)
	if err != nil {
		m.internalError(w, r, err)
		return
	}
	m.ws.DoTemplate(w, r, "views/best/drivers_team.p2", pongo2.Context{
		"dropOptions":   effectiveOptions(slots),
		"activeDrivers": activeOf(drivers),
		"inactive":      inactiveOf(drivers),
		"canDeactivate": len(activeOf(drivers)) > minDrivers,
		"deactivated":   r.URL.Query().Get("deactivated"),
		"reactivated":   r.URL.Query().Get("reactivated"),
		"changedFrom":   r.URL.Query().Get("from"),
		"nextUp":        nextUp,
		"nextUpAt":      slotLabel(slots, game.RotationNow(slots)),
		"team":          t,
		"drivers":       drivers,
		"maxDrivers":    maxDrivers,
		"canAdd":        len(drivers) < maxDrivers,
		"canRemove":     len(drivers) > minDrivers,
		"saved":         r.URL.Query().Get("saved") != "",
		"backList":      path.Join(m.basePath, "drivers"),
	})
}

// uiViewDriversTeamSubmit saves one team's driver names and, for the
// add and remove actions, grows or shrinks the roster by one.  Names
// are saved first, so typing a name and then pressing Add keeps it.
// Remove only ever drops the highest number, which keeps the roster
// contiguous (the rotation assumes drivers 1..N), and never the last
// driver.  A team still on the default roster has it stored first.
func (m *Module) uiViewDriversTeamSubmit(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	t, err := m.driverTeam(r)
	if err != nil {
		m.internalError(w, r, err)
		return
	}
	if err := r.ParseForm(); err != nil {
		m.internalError(w, r, err)
		return
	}

	// Add and remove change the roster size, so they take effect now
	// and are anchored (see rotation.go).
	slots, err := m.rotationSlots(ctx, t.ID)
	if err != nil {
		m.internalError(w, r, err)
		return
	}
	now := game.RotationNow(slots)

	err = m.db.Transaction(func(tx *gorm.DB) error {
		drivers, err := storedRoster(ctx, tx, t.ID)
		if err != nil {
			return err
		}
		for _, d := range drivers {
			key := "name_" + strconv.Itoa(d.Number)
			if _, ok := r.PostForm[key]; !ok {
				continue
			}
			name := cleanDriverName(r.PostForm.Get(key))
			if name == d.Name {
				continue
			}
			if err := tx.WithContext(ctx).Model(&TeamDriver{}).
				Where("id = ?", d.ID).
				Update("name", name).Error; err != nil {
				return err
			}
		}

		switch r.PostForm.Get("action") {
		case "add":
			return editRosterTx(ctx, tx, t.ID, now, addEdit(ctx, t.ID))
		case "remove":
			return editRosterTx(ctx, tx, t.ID, now, removeLastEdit(ctx))
		}
		return nil
	})
	if err != nil {
		m.internalError(w, r, explainEdit(err, slots))
		return
	}

	target := path.Join(m.basePath, "drivers", strconv.FormatUint(uint64(t.ID), 10))
	http.Redirect(w, r, target+"?saved=1", http.StatusSeeOther)
}

// nextUp is the driver due at the team's next unplayed match, for the
// roster page to confirm what a change will act on.
func (m *Module) nextUp(ctx context.Context, teamID uint, slots []game.RotationSlot) (*modules.Driver, error) {
	roster := driverRoster{m: m}
	rosters, err := roster.TeamDrivers(ctx)
	if err != nil {
		return nil, err
	}
	anchors, err := roster.RotationAnchors(ctx)
	if err != nil {
		return nil, err
	}
	return modules.DriverAt(game.RotationNow(slots), rosters[teamID], anchors[teamID]), nil
}

func inactiveOf(rows []TeamDriver) []TeamDriver {
	var out []TeamDriver
	for _, d := range rows {
		if d.Inactive {
			out = append(out, d)
		}
	}
	return out
}
