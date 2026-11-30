package team

// Packing groups declare which divisions' matches may share waves during
// schedule generation, in what order the groups play, and whether a break
// should separate a block from what came before it.
//
// The design is deliberately additive: a division that belongs to no
// packing group keeps the pre-packing behavior exactly, so an event that
// never touches this screen generates byte-identical schedules. Field
// pins (the game module's field form) remain the authority on which
// fields a division may use; packing only orders divisions in time and
// may narrow one to a field it is already pinned to.

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"path"
	"sort"
	"strconv"
	"strings"

	"github.com/flosch/pongo2/v6"
	"github.com/go-chi/chi/v5"
	"gorm.io/gorm"

	"github.com/gizmo-platform/gameday/pkg/db"
)

// maxPackBreak bounds how many match numbers one break may swallow, so a
// mistyped entry cannot silently blank a large stretch of the board.
const maxPackBreak = 20

// PackGroup is one ordered block of the schedule. Groups play in
// (Order, ID) order — the order the generator (schedgen's
// partitionPackingBlocks) emits them in, which the packing list mirrors —
// and the implicit default group holding every unassigned division plays
// ahead of them, because Order is never negative.
type PackGroup struct {
	ID   uint
	Name string `gorm:"uniqueIndex"`

	// Order places this block within the day. Lower runs earlier. It
	// is never negative (the form clamps it), so no group can sort
	// ahead of the implicit default group's fixed order of zero.
	Order int

	// BreakBefore is the number of match numbers reserved (and left
	// unplayed) before this block begins. Zero means no break.
	BreakBefore int

	Members []PackGroupMember
}

// PackGroupMember ties a division to a packing group. The unique index on
// DivisionID makes "a division belongs to at most one group" a schema
// guarantee rather than a convention the handlers hope everyone follows.
type PackGroupMember struct {
	ID          uint
	PackGroupID uint
	DivisionID  uint `gorm:"uniqueIndex"`
	Division    Division
	PackGroup   PackGroup

	// FieldID optionally narrows the division to a single field inside
	// this group, and must be one of the fields pinned to the division.
	// Nil means the division may use all of its pinned fields.
	FieldID *uint
}

// DivisionPacking is the packing plan for one division, the shape the
// game module consumes when it builds division configs.
type DivisionPacking struct {
	GroupID   uint
	GroupName string
	Order     int
	// Break is the number of match numbers reserved before the group's
	// block starts.
	Break int
	// FieldID is the division's narrowed field, or 0 when the division
	// should use all of its pinned fields.
	FieldID uint
}

// DivisionPacking returns the packing plan keyed by division ID.
// Divisions in no group are absent from the map, which is how callers
// distinguish "grouped" from "pack freely as before".
func (m *Module) DivisionPacking(ctx context.Context) (map[uint]DivisionPacking, error) {
	members, err := gorm.G[PackGroupMember](m.db.DB).
		Preload("PackGroup", nil).
		Find(ctx)
	if err != nil {
		return nil, err
	}

	out := make(map[uint]DivisionPacking, len(members))
	for _, mem := range members {
		pk := DivisionPacking{
			GroupID:   mem.PackGroupID,
			GroupName: mem.PackGroup.Name,
			Order:     mem.PackGroup.Order,
			Break:     mem.PackGroup.BreakBefore,
		}
		if mem.FieldID != nil {
			pk.FieldID = *mem.FieldID
		}
		out[mem.DivisionID] = pk
	}
	return out, nil
}

// PinnedField is one field pinned to a division through the game
// module's field form.
type PinnedField struct {
	ID   uint
	Name string
}

// pinnedFieldsByDivision reads the game module's division-to-field pins
// without importing the game module (game imports team; the reverse would
// be a dependency cycle). Pins are optional operator state, so every
// failure here degrades to "no pins" rather than an error: the packing
// screens stay usable, and narrowing is simply unavailable until the
// pins exist.
func (m *Module) pinnedFieldsByDivision(ctx context.Context) map[uint][]PinnedField {
	out := map[uint][]PinnedField{}
	if !m.db.Migrator().HasTable("field_divisions") {
		return out
	}

	rows, err := m.db.Raw().WithContext(ctx).Raw(
		"SELECT fd.division_id, fd.field_id, f.name " +
			"FROM field_divisions fd JOIN fields f ON f.id = fd.field_id").Rows()
	if err != nil {
		slog.Warn("packing: could not read field pins", "error", err)
		return out
	}
	defer rows.Close()

	for rows.Next() {
		var divID, fieldID uint
		var name string
		if err := rows.Scan(&divID, &fieldID, &name); err != nil {
			slog.Warn("packing: could not scan field pin row", "error", err)
			return out
		}
		out[divID] = append(out[divID], PinnedField{ID: fieldID, Name: name})
	}
	for id := range out {
		list := out[id]
		sort.Slice(list, func(i, j int) bool { return list[i].Name < list[j].Name })
	}
	return out
}

// --- Packing group UI ---

// PackListMember is one division's entry within a group's row on the
// packing list page.
type PackListMember struct {
	DivisionID   uint
	DivisionName string
	// FieldNote names the narrowed field, empty when the division uses
	// all of its pins.
	FieldNote string
}

// PackListRow is one packing group as the list page shows it. The group
// is embedded so templates keep reading {{ row.Name }} and friends
// directly.
type PackListRow struct {
	PackGroup
	Members []PackListMember
}

// PackFormRow is one division on the packing group form, carrying its
// checkbox state and the field narrowing options available to it.
type PackFormRow struct {
	Division Division
	Checked  bool
	Pinned   []PinnedField
	// Selected is the narrowed field ID from the submitted form, 0 when
	// "All pinned fields" is (or should be) chosen.
	Selected uint
}

func (m *Module) uiViewListPackGroups(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	groups, err := gorm.G[PackGroup](m.db.DB).Find(ctx)
	if err != nil {
		m.ws.DoTemplate(w, r, "errors/internal.p2", pongo2.Context{"error": err})
		return
	}
	members, err := gorm.G[PackGroupMember](m.db.DB).Preload("Division", nil).Find(ctx)
	if err != nil {
		m.ws.DoTemplate(w, r, "errors/internal.p2", pongo2.Context{"error": err})
		return
	}
	divisions, err := gorm.G[Division](m.db.DB).Find(ctx)
	if err != nil {
		m.ws.DoTemplate(w, r, "errors/internal.p2", pongo2.Context{"error": err})
		return
	}
	pins := m.pinnedFieldsByDivision(ctx)

	byGroup := make(map[uint][]PackListMember, len(groups))
	assigned := make(map[uint]struct{}, len(members))
	for _, mem := range members {
		note := ""
		if mem.FieldID != nil {
			note = fmt.Sprintf("Field %d", *mem.FieldID)
			for _, pin := range pins[mem.DivisionID] {
				if pin.ID == *mem.FieldID {
					note = pin.Name
					break
				}
			}
		}
		byGroup[mem.PackGroupID] = append(byGroup[mem.PackGroupID], PackListMember{
			DivisionID:   mem.DivisionID,
			DivisionName: mem.Division.Name,
			FieldNote:    note,
		})
		assigned[mem.DivisionID] = struct{}{}
	}
	for id := range byGroup {
		list := byGroup[id]
		sort.Slice(list, func(i, j int) bool { return list[i].DivisionName < list[j].DivisionName })
	}

	rows := make([]PackListRow, 0, len(groups))
	for _, group := range groups {
		rows = append(rows, PackListRow{PackGroup: group, Members: byGroup[group.ID]})
	}
	// The same (Order, ID) order the generator lays blocks out in, so
	// the list never claims one group plays first while the schedule
	// leads with another.
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].Order != rows[j].Order {
			return rows[i].Order < rows[j].Order
		}
		return rows[i].ID < rows[j].ID
	})

	// The list page calls out divisions in no group, because "which
	// divisions did I forget" is the question an operator checks before
	// generating a schedule.
	unassigned := make([]string, 0, len(divisions))
	for _, div := range divisions {
		if _, ok := assigned[div.ID]; !ok {
			unassigned = append(unassigned, div.Name)
		}
	}
	sort.Strings(unassigned)

	m.ws.DoTemplate(w, r, "views/team/packing/list.p2", pongo2.Context{
		"rows":       rows,
		"unassigned": unassigned,
	})
}

func (m *Module) uiViewAddPackGroup(w http.ResponseWriter, r *http.Request) {
	m.renderPackGroupForm(w, r, PackGroup{}, map[uint]uint{}, "")
}

func (m *Module) uiViewEditPackGroup(w http.ResponseWriter, r *http.Request) {
	id := m.ws.StrToUint(chi.URLParam(r, "pack_group_id"))
	if id == 0 {
		m.ws.DoTemplate(w, r, "errors/internal.p2", pongo2.Context{"error": errors.New("packing group not found")})
		return
	}

	group, err := gorm.G[PackGroup](m.db.DB).Where("id = ?", id).First(r.Context())
	if err != nil {
		m.ws.DoTemplate(w, r, "errors/internal.p2", pongo2.Context{"error": err})
		return
	}

	members, err := gorm.G[PackGroupMember](m.db.DB).Where("pack_group_id = ?", id).Find(r.Context())
	if err != nil {
		m.ws.DoTemplate(w, r, "errors/internal.p2", pongo2.Context{"error": err})
		return
	}

	// checked maps division ID to its narrowed field ID (0 = all pins),
	// the same shape the submit handler builds from the form.
	checked := make(map[uint]uint, len(members))
	for _, mem := range members {
		var fid uint
		if mem.FieldID != nil {
			fid = *mem.FieldID
		}
		checked[mem.DivisionID] = fid
	}

	m.renderPackGroupForm(w, r, group, checked, "")
}

// renderPackGroupForm draws the packing form from explicit values so a
// validation failure can re-show exactly what the operator submitted
// rather than silently discarding it. checked keys the divisions that are
// ticked to their narrowed field ID (0 = all pins).
func (m *Module) renderPackGroupForm(w http.ResponseWriter, r *http.Request, group PackGroup, checked map[uint]uint, formErr string) {
	divisions, err := gorm.G[Division](m.db.DB).Find(r.Context())
	if err != nil {
		m.ws.DoTemplate(w, r, "errors/internal.p2", pongo2.Context{"error": err})
		return
	}
	sort.Slice(divisions, func(i, j int) bool {
		return divisions[i].Name < divisions[j].Name
	})

	pins := m.pinnedFieldsByDivision(r.Context())
	rows := make([]PackFormRow, 0, len(divisions))
	for _, div := range divisions {
		row := PackFormRow{Division: div, Pinned: pins[div.ID]}
		if fid, ok := checked[div.ID]; ok {
			row.Checked = true
			row.Selected = fid
		}
		rows = append(rows, row)
	}

	m.ws.DoTemplate(w, r, "views/team/packing/form.p2", pongo2.Context{
		"group": group,
		"rows":  rows,
		"error": formErr,
	})
}

func (m *Module) uiViewUpsertPackGroup(w http.ResponseWriter, r *http.Request) {
	r.ParseForm()

	id := m.ws.StrToUint(chi.URLParam(r, "pack_group_id"))
	name := strings.TrimSpace(r.FormValue("group_name"))

	// A negative order would sort a group ahead of the ungrouped
	// divisions, which always play first, so it clamps to zero like a
	// negative break does.
	order, err := strconv.Atoi(r.FormValue("order"))
	if err != nil || order < 0 {
		order = 0
	}
	breakBefore, err := strconv.Atoi(r.FormValue("break_before"))
	if err != nil || breakBefore < 0 {
		breakBefore = 0
	}
	if breakBefore > maxPackBreak {
		breakBefore = maxPackBreak
	}

	// checked keys the ticked divisions to their narrowed field ID
	// (0 = all pins); ids preserves form order for deterministic
	// validation messages.
	checked := map[uint]uint{}
	var ids []uint
	for _, raw := range r.Form["division_id"] {
		divID, err := strconv.Atoi(raw)
		if err != nil || divID <= 0 {
			continue
		}
		var fieldID uint
		if fieldVal := r.FormValue(fmt.Sprintf("field_%d", divID)); fieldVal != "" {
			n, err := strconv.Atoi(fieldVal)
			if err != nil || n <= 0 {
				m.renderPackGroupForm(w, r,
					PackGroup{ID: id, Name: name, Order: order, BreakBefore: breakBefore},
					checked, fmt.Sprintf("The field selection for division %d is not valid.", divID))
				return
			}
			fieldID = uint(n)
		}
		if _, dup := checked[uint(divID)]; dup {
			continue
		}
		checked[uint(divID)] = fieldID
		ids = append(ids, uint(divID))
	}

	divisions, err := gorm.G[Division](m.db.DB).Find(r.Context())
	if err != nil {
		m.ws.DoTemplate(w, r, "errors/internal.p2", pongo2.Context{"error": err})
		return
	}
	divByID := make(map[uint]Division, len(divisions))
	for _, div := range divisions {
		divByID[div.ID] = div
	}

	formErr := ""
	if name == "" {
		formErr = "A packing group name is required."
	}

	// The unique index is the real guarantee; this check only turns the
	// inevitable constraint violation into a message the operator can
	// act on.
	if formErr == "" && len(ids) > 0 {
		holders, err := gorm.G[PackGroupMember](m.db.DB).
			Preload("PackGroup", nil).
			Where("division_id IN ?", ids).
			Find(r.Context())
		if err != nil {
			m.ws.DoTemplate(w, r, "errors/internal.p2", pongo2.Context{"error": err})
			return
		}
		for _, holder := range holders {
			if holder.PackGroupID == id {
				continue
			}
			div := divByID[holder.DivisionID]
			formErr = fmt.Sprintf("Division %s already belongs to packing group %s; remove it there first.",
				div.Name, holder.PackGroup.Name)
			break
		}
	}

	// Narrowing may only name a field the division is already pinned to:
	// field pins stay the authority on space, packing only decides time.
	if formErr == "" {
		pins := m.pinnedFieldsByDivision(r.Context())
		for _, divID := range ids {
			fieldID := checked[divID]
			if fieldID == 0 {
				continue
			}
			div, ok := divByID[divID]
			if !ok {
				formErr = "One of the chosen divisions no longer exists."
				break
			}
			pinned := false
			for _, pin := range pins[divID] {
				if pin.ID == fieldID {
					pinned = true
					break
				}
			}
			if !pinned {
				formErr = fmt.Sprintf("Division %s is not pinned to the chosen field; pin it on the field form first.", div.Name)
				break
			}
		}
	}

	if formErr == "" {
		other, err := gorm.G[PackGroup](m.db.DB).
			Where("name = ? AND id <> ?", name, id).
			First(r.Context())
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			m.ws.DoTemplate(w, r, "errors/internal.p2", pongo2.Context{"error": err})
			return
		}
		if other.ID != 0 {
			formErr = fmt.Sprintf("A packing group named %q already exists.", name)
		}
	}

	if formErr != "" {
		m.renderPackGroupForm(w, r,
			PackGroup{ID: id, Name: name, Order: order, BreakBefore: breakBefore},
			checked, formErr)
		return
	}

	group := PackGroup{ID: id, Name: name, Order: order, BreakBefore: breakBefore}
	err = m.db.Transaction(func(tx *gorm.DB) error {
		// InsertOrUpdate backfills group.ID on insert, which the member
		// rows below need.
		if err := db.InsertOrUpdate[PackGroup](r.Context(), tx, &group); err != nil {
			return err
		}
		// Membership is replaced wholesale so unchecking a division in
		// the form actually removes it from the group.
		if err := tx.Where("pack_group_id = ?", group.ID).Delete(&PackGroupMember{}).Error; err != nil {
			return err
		}
		for _, divID := range ids {
			mem := PackGroupMember{PackGroupID: group.ID, DivisionID: divID}
			if fid := checked[divID]; fid != 0 {
				mem.FieldID = &fid
			}
			if err := tx.Create(&mem).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		m.ws.DoTemplate(w, r, "errors/internal.p2", pongo2.Context{"error": err})
		return
	}

	http.Redirect(w, r, path.Join(m.basePath, "/packing"), http.StatusSeeOther)
}

// uiViewDeletePackGroup removes the group and its membership rows in one
// transaction so a division can never be left pointing at a deleted
// group.
func (m *Module) uiViewDeletePackGroup(w http.ResponseWriter, r *http.Request) {
	id := m.ws.StrToUint(chi.URLParam(r, "pack_group_id"))
	if id == 0 {
		m.ws.DoTemplate(w, r, "errors/internal.p2", pongo2.Context{"error": errors.New("packing group not found")})
		return
	}

	err := m.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("pack_group_id = ?", id).Delete(&PackGroupMember{}).Error; err != nil {
			return err
		}
		return tx.Delete(&PackGroup{ID: id}).Error
	})
	if err != nil {
		m.ws.DoTemplate(w, r, "errors/internal.p2", pongo2.Context{"error": err})
		return
	}

	http.Redirect(w, r, path.Join(m.basePath, "/packing"), http.StatusSeeOther)
}
