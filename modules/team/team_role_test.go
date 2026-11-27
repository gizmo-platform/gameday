package team

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"gorm.io/gorm"
)

// TestUpsertSetsRole exercises the team form's role select: setting,
// switching, clearing (empty value and the Standard token), and the
// clamp of a doctored unknown token.
func TestUpsertSetsRole(t *testing.T) {
	m, d := newTestModule(t)

	tm := Team{Name: "Roley", Number: 21}
	if err := d.Create(&tm).Error; err != nil {
		t.Fatalf("create team: %v", err)
	}
	open, err := gorm.G[Division](d.DB).Where(&Division{Name: "Open"}).First(context.Background())
	if err != nil {
		t.Fatalf("lookup Open division: %v", err)
	}
	base := "team_number=21&team_name=Roley&team_division=" + strconv.FormatUint(uint64(open.ID), 10)

	cases := []struct {
		field string
		want  ParticipationRole
	}{
		{"team_role=Exhibition", RoleExhibition},
		{"team_role=NonAdvancing", RoleNonAdvancing},
		{"team_role=", ""},
		{"team_role=Standard", ""},
		{"team_role=Bogus", ""}, // clamped: an unknown token cannot stick
	}
	for _, tc := range cases {
		code, body := routerReq(t, m, adminContext(), http.MethodPost, "/ui/mod/team/1/edit", base+"&"+tc.field)
		if code != http.StatusSeeOther {
			t.Fatalf("save (%s) = %d, want 303: %s", tc.field, code, body)
		}
		if got := fetchTeam(t, d, tm.ID); got.Role != tc.want {
			t.Errorf("after save (%s) role = %q, want %q", tc.field, got.Role, tc.want)
		}
	}
}

// TestCSVImportSetsRole verifies the bulk import reads the optional
// Role column: registered tokens land, the Standard token normalizes
// to the empty role, blanks stay empty, and an unknown token is
// stored verbatim (imports never drop an operator's data on the
// floor).
func TestCSVImportSetsRole(t *testing.T) {
	m, d := newTestModule(t)
	csv := "Name,Number,Division,Region,Role\n" +
		"Alpha,1,Open,North,Exhibition\n" +
		"Beta,2,Open,North,Standard\n" +
		"Gamma,3,Open,North,\n" +
		"Delta,4,Open,North,Whatever\n"

	if code, body := importCSV(t, m, csv); code != http.StatusSeeOther {
		t.Fatalf("import = %d, want 303: %s", code, body)
	}

	want := map[int]ParticipationRole{
		1: RoleExhibition,
		2: "",
		3: "",
		4: ParticipationRole("Whatever"),
	}
	for number, role := range want {
		if got := fetchTeamByNumber(t, d, number); got.Role != role {
			t.Errorf("team %d role = %q, want %q", number, got.Role, role)
		}
	}
}

// TestImportDoesNotResetRole mirrors the disabled-flag guarantee: a
// role an operator set onsite survives a re-import that names a
// different role, because role is insert-only in the upsert.
func TestImportDoesNotResetRole(t *testing.T) {
	m, d := newTestModule(t)
	csv := "Name,Number,Division,Region\nAlpha,1,Open,North\n"

	if code, body := importCSV(t, m, csv); code != http.StatusSeeOther {
		t.Fatalf("first import = %d, want 303: %s", code, body)
	}

	tm := fetchTeamByNumber(t, d, 1)
	if err := d.Model(&Team{}).Where("id = ?", tm.ID).Update("participation_role", "Exhibition").Error; err != nil {
		t.Fatalf("set role: %v", err)
	}

	// A re-import carrying another role must not overwrite the
	// onsite edit.
	reimport := "Name,Number,Division,Region,Role\nAlpha,1,Open,North,NonAdvancing\n"
	if code, body := importCSV(t, m, reimport); code != http.StatusSeeOther {
		t.Fatalf("re-import = %d, want 303: %s", code, body)
	}

	got := fetchTeam(t, d, tm.ID)
	if got.Role != RoleExhibition {
		t.Errorf("re-import changed the role to %q, want Exhibition preserved", got.Role)
	}
}

// TestEditFormShowsStoredRole verifies the edit form renders the
// role select with the stored role selected, including a stored role
// the registry does not know about (so editing cannot silently erase
// it).
func TestEditFormShowsStoredRole(t *testing.T) {
	m, d := newTestModule(t)

	tm := Team{Name: "Shown", Number: 22, Role: RoleNonAdvancing}
	if err := d.Create(&tm).Error; err != nil {
		t.Fatalf("create team: %v", err)
	}

	code, body := routerReq(t, m, adminContext(), http.MethodGet, "/ui/mod/team/1/edit", "")
	if code != http.StatusOK {
		t.Fatalf("edit form = %d, want 200: %s", code, body)
	}
	if !strings.Contains(body, "team_role") {
		t.Errorf("edit form has no role select: %s", body)
	}
	if !strings.Contains(body, `<option value="NonAdvancing" selected>`) {
		t.Errorf("edit form does not mark the stored role selected: %s", body)
	}
	if !strings.Contains(body, "<option value=\"\" ") || !strings.Contains(body, "Standard") {
		t.Errorf("edit form has no Standard option: %s", body)
	}

	// A stored role outside the registry still appears, selected.
	if err := d.Model(&Team{}).Where("id = ?", tm.ID).Update("participation_role", "Legacy").Error; err != nil {
		t.Fatalf("set legacy role: %v", err)
	}
	code, body = routerReq(t, m, adminContext(), http.MethodGet, "/ui/mod/team/1/edit", "")
	if code != http.StatusOK {
		t.Fatalf("edit form = %d, want 200: %s", code, body)
	}
	if !strings.Contains(body, `<option value="Legacy" selected>`) {
		t.Errorf("edit form drops an unregistered stored role: %s", body)
	}
}

// TestTeamListShowsRoleTag verifies the admin team list tags a
// roled team and shows nothing extra for a standard one.
func TestTeamListShowsRoleTag(t *testing.T) {
	m, _ := newTestModule(t)

	if _, err := m.upsertTeamRows(t.Context(), []TeamRow{
		{Name: "Tagged", Number: 23, Division: "Open", Region: "North", Role: "Exhibition"},
		{Name: "Plain", Number: 24, Division: "Open", Region: "North"},
	}); err != nil {
		t.Fatalf("seed teams: %v", err)
	}

	code, body := routerReq(t, m, adminContext(), http.MethodGet, "/ui/mod/team/", "")
	if code != http.StatusOK {
		t.Fatalf("list = %d, want 200: %s", code, body)
	}
	if !strings.Contains(body, `<span class="tag is-warning">Exhibition</span>`) {
		t.Errorf("list missing the role tag: %s", body)
	}
	if strings.Contains(body, `<span class="tag is-warning">Standard</span>`) {
		t.Errorf("list tags a standard team: %s", body)
	}
}
