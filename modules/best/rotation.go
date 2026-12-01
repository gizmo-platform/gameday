package best

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"

	"gorm.io/gorm"

	"github.com/gizmo-platform/gameday/modules"
	"github.com/gizmo-platform/gameday/modules/game"
)

// Rotation anchors (see modules.RotationAnchor) are what keep a roster
// change safe in the middle of a phase.  Every edit that changes which
// drivers are active (deactivate, reactivate, add, remove last,
// quick-set count) goes through editRosterTx, which records an anchor
// at the match the change takes effect from.  The anchor carries the
// active drivers under their own wristband numbers and starts on
// whoever was due there, so the rotation carries on from the right
// driver and simply skips a deactivated one, and matches before the
// change keep showing the driver who actually drove.

// DriverAnchor is one stored rotation anchor.  FromIndex is a rotation
// index (the team's competitive matches numbered across phases, see
// game.TeamRotationSlots); Start is the 0-based index, among the active
// drivers, of the driver up at FromIndex; Roster is the active drivers
// in force from then on, as JSON, so a later change cannot rewrite
// what came before.
type DriverAnchor struct {
	ID        uint
	TeamID    uint `gorm:"uniqueIndex:idx_best_driver_anchor,composite"`
	FromIndex int  `gorm:"uniqueIndex:idx_best_driver_anchor,composite"`
	Start     int
	Roster    string
}

func (DriverAnchor) TableName() string {
	return "best_driver_anchors"
}

// anchorDriver is one roster entry in an anchor's snapshot.  The name
// is stored as entered (blank when unnamed) so the "Driver #N" fallback
// stays computed, never stored.
type anchorDriver struct {
	Number int    `json:"number"`
	Name   string `json:"name,omitempty"`
}

// RotationSource is the part of the game module the rotation needs:
// a team's competitive matches in rotation order.
type RotationSource interface {
	TeamRotationSlots(ctx context.Context, teamID uint) ([]game.RotationSlot, error)
}

// laterChangeError refuses a change effective before an existing one:
// that later anchor was computed from the roster as it stood, so
// slipping an earlier change underneath it would leave it wrong.
type laterChangeError struct {
	FromIndex int
}

func (e *laterChangeError) Error() string {
	return fmt.Sprintf("a roster change already takes effect from rotation match %d; choose that match or a later one", e.FromIndex+1)
}

// rosterEdit changes a team's stored driver rows inside tx.  rows is
// every row, active or not, in number order.
type rosterEdit func(tx *gorm.DB, rows []TeamDriver) error

// activeOf is the rotation: the active drivers in number order.
func activeOf(rows []TeamDriver) []TeamDriver {
	out := make([]TeamDriver, 0, len(rows))
	for _, d := range rows {
		if !d.Inactive {
			out = append(out, d)
		}
	}
	return out
}

func sameNumbers(a, b []TeamDriver) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Number != b[i].Number {
			return false
		}
	}
	return true
}

// carryDue finds the driver who was due (index due in before) in the
// new rotation.  They keep their turn if still active; if they were
// taken out, the next active wristband number after theirs drives,
// wrapping to the lowest.  Matching by number rather than position is
// what keeps every other driver's place in the order unchanged.
func carryDue(before, after []TeamDriver, due int) int {
	if due < 0 || due >= len(before) || len(after) == 0 {
		return 0
	}
	n := before[due].Number
	for i, d := range after {
		if d.Number == n {
			return i
		}
	}
	for i, d := range after {
		if d.Number > n {
			return i
		}
	}
	return 0
}

func snapshotRoster(drivers []TeamDriver) string {
	snap := make([]anchorDriver, 0, len(drivers))
	for _, d := range drivers {
		snap = append(snap, anchorDriver{Number: d.Number, Name: strings.TrimSpace(d.Name)})
	}
	b, _ := json.Marshal(snap)
	return string(b)
}

func parseSnapshot(raw string) ([]modules.Driver, error) {
	var snap []anchorDriver
	if err := json.Unmarshal([]byte(raw), &snap); err != nil {
		return nil, err
	}
	out := make([]modules.Driver, 0, len(snap))
	for _, d := range snap {
		out = append(out, modules.Driver{
			Number: d.Number,
			Name:   modules.DriverDisplayName(d.Number, d.Name),
			Named:  d.Name != "",
		})
	}
	return out, nil
}

func toRotationAnchors(rows []DriverAnchor) ([]modules.RotationAnchor, error) {
	out := make([]modules.RotationAnchor, 0, len(rows))
	for _, a := range rows {
		drivers, err := parseSnapshot(a.Roster)
		if err != nil {
			return nil, fmt.Errorf("rotation anchor %d: %w", a.ID, err)
		}
		out = append(out, modules.RotationAnchor{FromIndex: a.FromIndex, Start: a.Start, Drivers: drivers})
	}
	return out, nil
}

// RotationAnchors implements modules.DriverRoster.
func (r driverRoster) RotationAnchors(ctx context.Context) (map[uint][]modules.RotationAnchor, error) {
	if r.m == nil || r.m.db == nil {
		return nil, nil
	}
	rows, err := gorm.G[DriverAnchor](r.m.db.DB).Order("team_id ASC, from_index ASC").Find(ctx)
	if err != nil {
		return nil, err
	}
	byTeam := make(map[uint][]DriverAnchor)
	for _, a := range rows {
		byTeam[a.TeamID] = append(byTeam[a.TeamID], a)
	}
	out := make(map[uint][]modules.RotationAnchor, len(byTeam))
	for teamID, as := range byTeam {
		if out[teamID], err = toRotationAnchors(as); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// rotationSlots is a team's competitive matches in rotation order;
// empty without a game module.
func (m *Module) rotationSlots(ctx context.Context, teamID uint) ([]game.RotationSlot, error) {
	if m.rs == nil {
		return nil, nil
	}
	return m.rs.TeamRotationSlots(ctx, teamID)
}

// rotationNow is the rotation index a change made "now" takes effect
// from (game.RotationNow).
func (m *Module) rotationNow(ctx context.Context, teamID uint) (int, error) {
	slots, err := m.rotationSlots(ctx, teamID)
	if err != nil {
		return 0, err
	}
	return game.RotationNow(slots), nil
}

// editRosterTx applies a roster edit effective from rotation index
// effective, recording the anchor that keeps the rotation continuous
// across it.  An edit that leaves the active drivers unchanged (a
// name, or an inactive row at the top removed) records nothing.
func editRosterTx(ctx context.Context, tx *gorm.DB, teamID uint, effective int, edit rosterEdit) error {
	if effective < 0 {
		effective = 0
	}
	rows, err := storedRoster(ctx, tx, teamID)
	if err != nil {
		return err
	}
	before := activeOf(rows)
	var anchors []DriverAnchor
	if err := tx.WithContext(ctx).Where("team_id = ?", teamID).Order("from_index ASC").Find(&anchors).Error; err != nil {
		return err
	}
	if n := len(anchors); n > 0 && anchors[n-1].FromIndex > effective {
		return &laterChangeError{FromIndex: anchors[n-1].FromIndex}
	}
	rot, err := toRotationAnchors(anchors)
	if err != nil {
		return err
	}
	// Who is due at the effective match, as the rotation stands.  The
	// effective match is at or after the latest anchor, so this indexes
	// the current active drivers.
	due := modules.RotationIndex(effective, len(before), rot)

	if err := edit(tx, rows); err != nil {
		return err
	}
	var all []TeamDriver
	if err := tx.WithContext(ctx).Where("team_id = ?", teamID).Order("number ASC").Find(&all).Error; err != nil {
		return err
	}
	after := activeOf(all)
	if len(after) < minDrivers {
		return fmt.Errorf("a team must have at least %d active driver", minDrivers)
	}
	if sameNumbers(before, after) {
		return nil
	}
	start := carryDue(before, after, due)

	// The first change after matches were played pins the rotation as
	// it was before it, so those matches keep their drivers.
	if len(anchors) == 0 && effective > 0 {
		base := DriverAnchor{TeamID: teamID, FromIndex: 0, Start: 0, Roster: snapshotRoster(before)}
		if err := tx.WithContext(ctx).Create(&base).Error; err != nil {
			return err
		}
	}
	// A second change at the same match replaces the first: it was
	// measured from the rotation that anchor produced.
	if err := tx.WithContext(ctx).
		Where("team_id = ? AND from_index = ?", teamID, effective).
		Delete(&DriverAnchor{}).Error; err != nil {
		return err
	}
	anchor := DriverAnchor{TeamID: teamID, FromIndex: effective, Start: start, Roster: snapshotRoster(after)}
	return tx.WithContext(ctx).Create(&anchor).Error
}

// editRoster runs editRosterTx in its own transaction.
func (m *Module) editRoster(ctx context.Context, teamID uint, effective int, edit rosterEdit) error {
	return m.db.Transaction(func(tx *gorm.DB) error {
		return editRosterTx(ctx, tx, teamID, effective, edit)
	})
}

// setActiveEdit deactivates or reactivates one driver.  Nobody is
// renumbered: the numbers are on wristbands.  A deactivated driver is
// skipped from then on; a reactivated one rejoins the rotation in
// number order.
func setActiveEdit(ctx context.Context, number int, active bool) rosterEdit {
	return func(tx *gorm.DB, rows []TeamDriver) error {
		for _, d := range rows {
			if d.Number != number {
				continue
			}
			if d.Inactive == !active {
				if active {
					return fmt.Errorf("driver #%d is already active", number)
				}
				return fmt.Errorf("driver #%d is already inactive", number)
			}
			return tx.WithContext(ctx).Model(&TeamDriver{}).
				Where("id = ?", d.ID).
				Update("inactive", !active).Error
		}
		return fmt.Errorf("the team has no driver #%d", number)
	}
}

// addEdit issues the next wristband number: one above the highest ever
// on the roster, active or not, so a number is never handed out twice.
func addEdit(ctx context.Context, teamID uint) rosterEdit {
	return func(tx *gorm.DB, rows []TeamDriver) error {
		if len(rows) >= maxDrivers {
			return fmt.Errorf("a team can have at most %d drivers", maxDrivers)
		}
		next := 1
		if len(rows) > 0 {
			next = rows[len(rows)-1].Number + 1
		}
		return tx.WithContext(ctx).Create(&TeamDriver{TeamID: teamID, Number: next}).Error
	}
}

// removeLastEdit deletes the highest-numbered driver, active or not: a
// setup correction for a roster entered one too long.  Taking a driver
// out of an event in progress is a deactivation, which keeps the row.
func removeLastEdit(ctx context.Context) rosterEdit {
	return func(tx *gorm.DB, rows []TeamDriver) error {
		if len(rows) <= minDrivers {
			return fmt.Errorf("a team must have at least %d driver", minDrivers)
		}
		return tx.WithContext(ctx).Delete(&TeamDriver{}, rows[len(rows)-1].ID).Error
	}
}

// countEdit makes the roster exactly drivers 1..n (clamped): numbers
// above n are deleted, missing ones created unnamed, and surviving
// drivers keep their names and active state.
func countEdit(ctx context.Context, teamID uint, n int) rosterEdit {
	n = clampDriverCount(n)
	return func(tx *gorm.DB, rows []TeamDriver) error {
		if err := tx.WithContext(ctx).
			Where("team_id = ? AND number > ?", teamID, n).
			Delete(&TeamDriver{}).Error; err != nil {
			return err
		}
		have := make(map[int]bool, len(rows))
		for _, d := range rows {
			have[d.Number] = true
		}
		for k := 1; k <= n; k++ {
			if have[k] {
				continue
			}
			if err := tx.WithContext(ctx).Create(&TeamDriver{TeamID: teamID, Number: k}).Error; err != nil {
				return err
			}
		}
		return nil
	}
}

// effectiveOption is one choice in the deactivate and reactivate forms' "effective from"
// select.
type effectiveOption struct {
	Value    string
	Label    string
	Selected bool
}

// slotLabel names a rotation index for the operator.
func slotLabel(slots []game.RotationSlot, idx int) string {
	if idx >= 0 && idx < len(slots) {
		return fmt.Sprintf("%s match %d", slots[idx].PhaseName, slots[idx].Match)
	}
	return "the first match after those scheduled"
}

// effectiveOptions lists "Now" (preselected, resolved again at submit
// so a stale page still means now), then every match the team has in
// rotation order, then the point after its last scheduled match.
func effectiveOptions(slots []game.RotationSlot) []effectiveOption {
	now := game.RotationNow(slots)
	opts := []effectiveOption{{Value: "now", Label: "Now (from " + slotLabel(slots, now) + ")", Selected: true}}
	for _, s := range slots {
		label := slotLabel(slots, s.Index)
		if s.Started {
			label += " (started)"
		}
		opts = append(opts, effectiveOption{Value: strconv.Itoa(s.Index), Label: label})
	}
	opts = append(opts, effectiveOption{Value: strconv.Itoa(len(slots)), Label: "After the last scheduled match"})
	return opts
}

// parseEffective resolves the submitted "effective from" value to a
// rotation index.
func parseEffective(raw string, slots []game.RotationSlot) (int, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || strings.EqualFold(raw, "now") {
		return game.RotationNow(slots), nil
	}
	idx, err := strconv.Atoi(raw)
	if err != nil || idx < 0 || idx > len(slots) {
		return 0, fmt.Errorf("unknown effective-from match %q", raw)
	}
	return idx, nil
}

// explainEdit rewrites a later-change refusal in terms of the match it
// names.
func explainEdit(err error, slots []game.RotationSlot) error {
	var later *laterChangeError
	if errors.As(err, &later) {
		return fmt.Errorf("a roster change already takes effect from %s; choose that match or a later one", slotLabel(slots, later.FromIndex))
	}
	return err
}

// uiViewDriversSetActive deactivates (active false) or reactivates a
// driver effective from the chosen match.
func (m *Module) uiViewDriversSetActive(active bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		t, err := m.driverTeam(r)
		if err != nil {
			m.internalError(w, r, err)
			return
		}
		number, err := strconv.Atoi(strings.TrimSpace(r.FormValue("number")))
		if err != nil {
			m.internalError(w, r, fmt.Errorf("driver %q is not a roster number", r.FormValue("number")))
			return
		}
		slots, err := m.rotationSlots(ctx, t.ID)
		if err != nil {
			m.internalError(w, r, err)
			return
		}
		effective, err := parseEffective(r.FormValue("from"), slots)
		if err != nil {
			m.internalError(w, r, err)
			return
		}
		if err := m.editRoster(ctx, t.ID, effective, setActiveEdit(ctx, number, active)); err != nil {
			m.internalError(w, r, explainEdit(err, slots))
			return
		}
		done := "deactivated"
		if active {
			done = "reactivated"
		}
		q := url.Values{done: {strconv.Itoa(number)}, "from": {slotLabel(slots, effective)}}
		target := path.Join(m.basePath, "drivers", strconv.FormatUint(uint64(t.ID), 10))
		http.Redirect(w, r, target+"?"+q.Encode(), http.StatusSeeOther)
	}
}
