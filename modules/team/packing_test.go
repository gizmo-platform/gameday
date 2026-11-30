package team

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/gizmo-platform/gameday/pkg/db"
	"gorm.io/gorm"
)

func seedPackDivision(t *testing.T, d *db.DB, name string, id uint) Division {
	t.Helper()
	div := Division{Name: name, ID: id}
	if err := d.Create(&div).Error; err != nil {
		t.Fatalf("create division %s: %v", name, err)
	}
	return div
}

// createPinTables stands in for the game module's field form: the pins
// live in game tables the team module only reads, so tests create them
// by hand.
func createPinTables(t *testing.T, d *db.DB) {
	t.Helper()
	if err := d.Exec(`CREATE TABLE fields (id integer primary key, name text)`).Error; err != nil {
		t.Fatalf("create fields: %v", err)
	}
	if err := d.Exec(`CREATE TABLE field_divisions (field_id integer, division_id integer)`).Error; err != nil {
		t.Fatalf("create field_divisions: %v", err)
	}
}

func packGroupCount(t *testing.T, d *db.DB) int64 {
	t.Helper()
	var count int64
	if err := d.Model(&PackGroup{}).Count(&count).Error; err != nil {
		t.Fatalf("count groups: %v", err)
	}
	return count
}

func packMembers(t *testing.T, d *db.DB, groupID uint) []PackGroupMember {
	t.Helper()
	members, err := gorm.G[PackGroupMember](d.DB).
		Where("pack_group_id = ?", groupID).
		Find(context.Background())
	if err != nil {
		t.Fatalf("members of group %d: %v", groupID, err)
	}
	return members
}

func TestPackGroupCRUDRoundTrip(t *testing.T) {
	m, d := newTestModule(t)
	alpha := seedPackDivision(t, d, "Alpha Cup", 101)
	beta := seedPackDivision(t, d, "Beta Cup", 102)

	// Mutations are guard-protected; the list page is not.
	if code, _ := routerReq(t, m, nil, http.MethodPost, "/ui/mod/team/packing/add", "group_name=X"); code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated POST /packing/add = %d, want 401", code)
	}

	form := "group_name=Bracket&order=1&break_before=1&division_id=" +
		strconv.FormatUint(uint64(alpha.ID), 10) + "&division_id=" +
		strconv.FormatUint(uint64(beta.ID), 10)
	code, body := routerReq(t, m, adminContext(), http.MethodPost, "/ui/mod/team/packing/add", form)
	if code != http.StatusSeeOther {
		t.Fatalf("POST /packing/add = %d, want 303: %s", code, body)
	}

	groups, err := gorm.G[PackGroup](d.DB).Find(context.Background())
	if err != nil || len(groups) != 1 {
		t.Fatalf("groups after add = %+v (err %v), want exactly one", groups, err)
	}
	group := groups[0]
	if group.Name != "Bracket" || group.Order != 1 || group.BreakBefore != 1 {
		t.Errorf("stored group = %+v, want Bracket/order 1/break 1", group)
	}

	members := packMembers(t, d, group.ID)
	if len(members) != 2 {
		t.Fatalf("members after add = %d, want 2", len(members))
	}
	for _, mem := range members {
		if mem.FieldID != nil {
			t.Errorf("member %d carries narrowing %v, want none", mem.DivisionID, *mem.FieldID)
		}
	}

	// The list page shows the group, both divisions, and names the
	// still-unassigned Open division.
	code, body = routerReq(t, m, adminContext(), http.MethodGet, "/ui/mod/team/packing", "")
	if code != http.StatusOK {
		t.Fatalf("GET /packing = %d, want 200: %s", code, body)
	}
	for _, want := range []string{"Bracket", "Alpha Cup", "Beta Cup", "Open", "/packing/add", "Break Before"} {
		if !strings.Contains(body, want) {
			t.Errorf("packing list missing %q", want)
		}
	}

	// Edit replaces membership wholesale: Beta drops out when unticked.
	editForm := "group_name=Bracket Renamed&order=0&break_before=0&division_id=" +
		strconv.FormatUint(uint64(alpha.ID), 10)
	code, body = routerReq(t, m, adminContext(), http.MethodPost,
		"/ui/mod/team/packing/"+strconv.FormatUint(uint64(group.ID), 10)+"/edit", editForm)
	if code != http.StatusSeeOther {
		t.Fatalf("POST /packing/{id}/edit = %d, want 303: %s", code, body)
	}
	updated, err := gorm.G[PackGroup](d.DB).Where("id = ?", group.ID).First(context.Background())
	if err != nil || updated.Name != "Bracket Renamed" || updated.BreakBefore != 0 {
		t.Fatalf("group after edit = %+v (err %v)", updated, err)
	}
	members = packMembers(t, d, group.ID)
	if len(members) != 1 || members[0].DivisionID != alpha.ID {
		t.Fatalf("members after edit = %+v, want only Alpha Cup", members)
	}

	// The edit page offers Alpha checked.
	code, body = routerReq(t, m, adminContext(), http.MethodGet,
		"/ui/mod/team/packing/"+strconv.FormatUint(uint64(group.ID), 10)+"/edit", "")
	if code != http.StatusOK {
		t.Fatalf("GET /packing/{id}/edit = %d, want 200: %s", code, body)
	}
	if !strings.Contains(body, "Bracket Renamed") {
		t.Error("edit page does not show the group name")
	}

	// Delete clears the members along with the group.
	code, body = routerReq(t, m, adminContext(), http.MethodPost,
		"/ui/mod/team/packing/"+strconv.FormatUint(uint64(group.ID), 10)+"/delete", "")
	if code != http.StatusSeeOther {
		t.Fatalf("POST /packing/{id}/delete = %d, want 303: %s", code, body)
	}
	if got := packGroupCount(t, d); got != 0 {
		t.Errorf("groups after delete = %d, want 0", got)
	}
	if got := packMembers(t, d, group.ID); len(got) != 0 {
		t.Errorf("members after delete = %+v, want none", got)
	}
}

func TestPackGroupNameRequired(t *testing.T) {
	m, d := newTestModule(t)
	alpha := seedPackDivision(t, d, "Alpha Cup", 101)

	form := "group_name=&order=1&division_id=" + strconv.FormatUint(uint64(alpha.ID), 10)
	code, body := routerReq(t, m, adminContext(), http.MethodPost, "/ui/mod/team/packing/add", form)
	if code != http.StatusOK {
		t.Fatalf("POST /packing/add with blank name = %d, want 200 re-render: %s", code, body)
	}
	if !strings.Contains(body, "name is required") {
		t.Error("blank name does not produce a required-name message")
	}
	if got := packGroupCount(t, d); got != 0 {
		t.Errorf("groups after rejected add = %d, want 0", got)
	}
}

func TestPackGroupOnePerDivisionClash(t *testing.T) {
	m, d := newTestModule(t)
	alpha := seedPackDivision(t, d, "Alpha Cup", 101)

	form := "group_name=First&division_id=" + strconv.FormatUint(uint64(alpha.ID), 10)
	if code, body := routerReq(t, m, adminContext(), http.MethodPost, "/ui/mod/team/packing/add", form); code != http.StatusSeeOther {
		t.Fatalf("first add = %d, want 303: %s", code, body)
	}

	// A second group claiming the same division gets the friendly clash
	// message and writes nothing.
	form = "group_name=Second&division_id=" + strconv.FormatUint(uint64(alpha.ID), 10)
	code, body := routerReq(t, m, adminContext(), http.MethodPost, "/ui/mod/team/packing/add", form)
	if code != http.StatusOK {
		t.Fatalf("clashing add = %d, want 200 re-render: %s", code, body)
	}
	if !strings.Contains(body, "already belongs") || !strings.Contains(body, "First") {
		t.Error("clash message does not name the division and its current group")
	}
	if got := packGroupCount(t, d); got != 1 {
		t.Errorf("groups after clash = %d, want 1", got)
	}

	// Re-saving the owning group with the division still ticked is not a
	// clash with itself.
	groups, _ := gorm.G[PackGroup](d.DB).Find(context.Background())
	form = "group_name=First Renamed&division_id=" + strconv.FormatUint(uint64(alpha.ID), 10)
	code, _ = routerReq(t, m, adminContext(), http.MethodPost,
		"/ui/mod/team/packing/"+strconv.FormatUint(uint64(groups[0].ID), 10)+"/edit", form)
	if code != http.StatusSeeOther {
		t.Fatalf("own-group re-save = %d, want 303", code)
	}
}

func TestPackGroupNarrowingRequiresPin(t *testing.T) {
	m, d := newTestModule(t)
	alpha := seedPackDivision(t, d, "Alpha Cup", 101)

	// With no pins at all, narrowing is refused with the pin-first
	// instruction and nothing is written.
	form := "group_name=Finals&division_id=" + strconv.FormatUint(uint64(alpha.ID), 10) + "&field_" + strconv.FormatUint(uint64(alpha.ID), 10) + "=7"
	code, body := routerReq(t, m, adminContext(), http.MethodPost, "/ui/mod/team/packing/add", form)
	if code != http.StatusOK {
		t.Fatalf("narrowed add without pins = %d, want 200 re-render: %s", code, body)
	}
	if !strings.Contains(body, "is not pinned") {
		t.Error("missing pin does not produce the pin-it-first message")
	}
	if got := packGroupCount(t, d); got != 0 {
		t.Errorf("groups after unpinned narrowing = %d, want 0", got)
	}

	// Once the field exists and the division is pinned to it, the same
	// submission stores the narrowing.
	createPinTables(t, d)
	if err := d.Exec(`INSERT INTO fields (id, name) VALUES (7, 'Center')`).Error; err != nil {
		t.Fatalf("insert field: %v", err)
	}
	if err := d.Exec(`INSERT INTO field_divisions (field_id, division_id) VALUES (7, ?)`, alpha.ID).Error; err != nil {
		t.Fatalf("insert pin: %v", err)
	}

	code, body = routerReq(t, m, adminContext(), http.MethodPost, "/ui/mod/team/packing/add", form)
	if code != http.StatusSeeOther {
		t.Fatalf("narrowed add with pin = %d, want 303: %s", code, body)
	}
	groups, _ := gorm.G[PackGroup](d.DB).Find(context.Background())
	if len(groups) != 1 {
		t.Fatalf("groups = %+v, want one", groups)
	}
	members := packMembers(t, d, groups[0].ID)
	if len(members) != 1 || members[0].FieldID == nil || *members[0].FieldID != 7 {
		t.Fatalf("members = %+v, want one narrowed to field 7", members)
	}

	// The edit page lists the pinned field as an option, and the list
	// page names it.
	code, body = routerReq(t, m, adminContext(), http.MethodGet,
		"/ui/mod/team/packing/"+strconv.FormatUint(uint64(groups[0].ID), 10)+"/edit", "")
	if code != http.StatusOK || !strings.Contains(body, "Center") {
		t.Errorf("edit page pin options missing (code %d): %s", code, body)
	}
	code, body = routerReq(t, m, adminContext(), http.MethodGet, "/ui/mod/team/packing", "")
	if code != http.StatusOK || !strings.Contains(body, "Center only") {
		t.Errorf("list page does not name the narrowed field (code %d)", code)
	}
}

func TestDivisionPackingMap(t *testing.T) {
	m, d := newTestModule(t)
	alpha := seedPackDivision(t, d, "Alpha Cup", 101)
	beta := seedPackDivision(t, d, "Beta Cup", 102)

	createPinTables(t, d)
	if err := d.Exec(`INSERT INTO fields (id, name) VALUES (9, 'Court Nine')`).Error; err != nil {
		t.Fatalf("insert field: %v", err)
	}
	if err := d.Exec(`INSERT INTO field_divisions (field_id, division_id) VALUES (9, ?)`, beta.ID).Error; err != nil {
		t.Fatalf("insert pin: %v", err)
	}

	form := "group_name=UIL&order=2&break_before=1&division_id=" +
		strconv.FormatUint(uint64(alpha.ID), 10) + "&division_id=" +
		strconv.FormatUint(uint64(beta.ID), 10) + "&field_" +
		strconv.FormatUint(uint64(beta.ID), 10) + "=9"
	if code, body := routerReq(t, m, adminContext(), http.MethodPost, "/ui/mod/team/packing/add", form); code != http.StatusSeeOther {
		t.Fatalf("add = %d, want 303: %s", code, body)
	}

	packing, err := m.DivisionPacking(context.Background())
	if err != nil {
		t.Fatalf("DivisionPacking: %v", err)
	}
	if len(packing) != 2 {
		t.Fatalf("packing map = %+v, want two entries", packing)
	}

	pkAlpha := packing[alpha.ID]
	if pkAlpha.GroupName != "UIL" || pkAlpha.Order != 2 || pkAlpha.Break != 1 || pkAlpha.FieldID != 0 {
		t.Errorf("alpha packing = %+v, want UIL/order 2/break 1/no narrowing", pkAlpha)
	}
	if pkAlpha.GroupID == 0 {
		t.Error("alpha packing carries no group ID")
	}

	pkBeta := packing[beta.ID]
	if pkBeta.FieldID != 9 {
		t.Errorf("beta packing = %+v, want narrowing to field 9", pkBeta)
	}

	// Open is in no group and must be absent from the map so the game
	// module keeps packing it freely.
	open, err := gorm.G[Division](d.DB).Where("name = ?", "Open").First(context.Background())
	if err != nil {
		t.Fatalf("load Open division: %v", err)
	}
	if _, ok := packing[open.ID]; ok {
		t.Error("unassigned division appears in the packing map")
	}
}

// TestPackGroupBreakClamp covers the bound on a typed break: a value over
// maxPackBreak is clamped rather than refused, so one mistyped entry
// cannot blank a large stretch of the board's numbering, and a negative
// entry becomes no break rather than a block that starts before the day.
func TestPackGroupBreakClamp(t *testing.T) {
	m, d := newTestModule(t)

	tests := []struct {
		name  string
		slug  string
		value string
		want  int
	}{
		{name: "within the bound stores as typed", slug: "typed", value: "2", want: 2},
		{name: "over the bound clamps", slug: "high", value: "999", want: maxPackBreak},
		{name: "negative becomes no break", slug: "negative", value: "-5", want: 0},
		{name: "not a number becomes no break", slug: "gibberish", value: "soon", want: 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			// A division belongs to one group, so each case needs
			// its own; the clash refusal is covered separately.
			div := seedPackDivision(t, d, "Clamp "+tc.slug, 0)

			form := "group_name=Break-" + tc.slug + "&order=1&break_before=" + tc.value +
				"&division_id=" + strconv.FormatUint(uint64(div.ID), 10)
			code, body := routerReq(t, m, adminContext(), http.MethodPost, "/ui/mod/team/packing/add", form)
			if code != http.StatusSeeOther {
				t.Fatalf("POST /packing/add = %d, want 303: %s", code, body)
			}

			groups, err := gorm.G[PackGroup](d.DB).Where("name = ?", "Break-"+tc.slug).Find(context.Background())
			if err != nil || len(groups) != 1 {
				t.Fatalf("groups after add = %+v (err %v), want exactly one", groups, err)
			}
			if groups[0].BreakBefore != tc.want {
				t.Errorf("stored break = %d, want %d", groups[0].BreakBefore, tc.want)
			}
		})
	}
}

// TestPackGroupListMatchesGenerationOrder pins the list page to the order
// schedgen lays blocks out in: (Order, ID). Breaking ties on the lowest
// member division instead put a later-created group holding a low
// division ID first on the list while the schedule led with the other.
func TestPackGroupListMatchesGenerationOrder(t *testing.T) {
	m, d := newTestModule(t)
	high := seedPackDivision(t, d, "High Division", 301)
	low := seedPackDivision(t, d, "Low Division", 3)

	for _, g := range []struct{ name, div string }{
		{"First Created", strconv.FormatUint(uint64(high.ID), 10)},
		{"Second Created", strconv.FormatUint(uint64(low.ID), 10)},
	} {
		form := "group_name=" + strings.ReplaceAll(g.name, " ", "+") + "&order=0&break_before=0&division_id=" + g.div
		if code, body := routerReq(t, m, adminContext(), http.MethodPost, "/ui/mod/team/packing/add", form); code != http.StatusSeeOther {
			t.Fatalf("add %s = %d: %s", g.name, code, body)
		}
	}

	code, body := routerReq(t, m, adminContext(), http.MethodGet, "/ui/mod/team/packing", "")
	if code != http.StatusOK {
		t.Fatalf("GET /packing = %d", code)
	}
	first, second := strings.Index(body, "First Created"), strings.Index(body, "Second Created")
	if first < 0 || second < 0 {
		t.Fatalf("list is missing a group: first=%d second=%d", first, second)
	}
	if first > second {
		t.Error("list puts the later group first although generation emits groups of equal order by ID")
	}
}

// TestPackGroupOrderClamp covers Order's floor: a negative order would
// sort a group ahead of the ungrouped divisions, which always play first,
// so it is stored as zero.
func TestPackGroupOrderClamp(t *testing.T) {
	m, d := newTestModule(t)
	div := seedPackDivision(t, d, "Negative Order", 0)

	form := "group_name=Negative&order=-3&break_before=0&division_id=" + strconv.FormatUint(uint64(div.ID), 10)
	if code, body := routerReq(t, m, adminContext(), http.MethodPost, "/ui/mod/team/packing/add", form); code != http.StatusSeeOther {
		t.Fatalf("POST /packing/add = %d: %s", code, body)
	}
	groups, err := gorm.G[PackGroup](d.DB).Where("name = ?", "Negative").Find(context.Background())
	if err != nil || len(groups) != 1 {
		t.Fatalf("groups = %+v (err %v), want one", groups, err)
	}
	if groups[0].Order != 0 {
		t.Errorf("stored order = %d, want 0", groups[0].Order)
	}
}

// TestDeleteDivisionRemovesPackMembership covers deleting a division that
// belongs to a packing group: the membership goes with it (Postgres would
// otherwise refuse the delete on the member's foreign key, and SQLite
// would leave a nameless member on the list), and the group survives.
func TestDeleteDivisionRemovesPackMembership(t *testing.T) {
	m, d := newTestModule(t)
	gone := seedPackDivision(t, d, "Going Away", 0)
	stays := seedPackDivision(t, d, "Staying Put", 0)

	form := "group_name=Survivor&order=1&break_before=0" +
		"&division_id=" + strconv.FormatUint(uint64(gone.ID), 10) +
		"&division_id=" + strconv.FormatUint(uint64(stays.ID), 10)
	if code, body := routerReq(t, m, adminContext(), http.MethodPost, "/ui/mod/team/packing/add", form); code != http.StatusSeeOther {
		t.Fatalf("POST /packing/add = %d: %s", code, body)
	}

	code, body := routerReq(t, m, adminContext(), http.MethodPost,
		"/ui/mod/team/divisions/"+strconv.FormatUint(uint64(gone.ID), 10)+"/delete", "")
	if code != http.StatusSeeOther {
		t.Fatalf("delete division = %d, want 303: %s", code, body)
	}

	var members []PackGroupMember
	if err := d.Find(&members).Error; err != nil {
		t.Fatalf("members: %v", err)
	}
	if len(members) != 1 || members[0].DivisionID != stays.ID {
		t.Errorf("members after delete = %+v, want only %s", members, stays.Name)
	}
	if packGroupCount(t, d) != 1 {
		t.Error("deleting a member division removed its group")
	}
}
