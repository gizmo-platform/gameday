package best

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/the-maldridge/authware"

	"github.com/gizmo-platform/gameday/modules"
	"github.com/gizmo-platform/gameday/pkg/db"
	"github.com/gizmo-platform/gameday/pkg/web"
)

// grantContext is a logged-in user holding exactly the given BEST
// grants (none means a bare login, which the guards answer with 403).
func grantContext(grants ...string) context.Context {
	perms := make([]web.Permission, 0, len(grants))
	for _, g := range grants {
		perms = append(perms, web.Permission{Module: ModuleName, Grant: g})
	}
	ctx := context.WithValue(context.Background(), authware.UserKey{}, authware.User{Identity: "staff"})
	return context.WithValue(ctx, web.ProfileKey{}, web.Profile{Username: "staff", Permissions: perms})
}

// serve runs a request through the module router, as production does
// beneath its /ui/mod/best mount.
func serve(t *testing.T, m *Module, ctx context.Context, method, target string, form url.Values) *httptest.ResponseRecorder {
	t.Helper()
	var body *strings.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	} else {
		body = strings.NewReader("")
	}
	req := httptest.NewRequest(method, target, body)
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	req = req.WithContext(ctx)
	w := httptest.NewRecorder()
	m.Router().ServeHTTP(w, req)
	return w
}

func driversOf(t *testing.T, m *Module, teamID uint) []TeamDriver {
	t.Helper()
	ds, err := m.teamDrivers(context.Background(), teamID)
	if err != nil {
		t.Fatalf("load drivers: %v", err)
	}
	return ds
}

func numbers(ds []TeamDriver) []int {
	out := make([]int, 0, len(ds))
	for _, d := range ds {
		out = append(out, d.Number)
	}
	return out
}

func equalInts(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// storedCount is how many driver rows a team has actually stored, as
// opposed to the default roster teamDrivers reports for none.
func storedCount(t *testing.T, d *db.DB, teamID uint) int64 {
	t.Helper()
	var n int64
	if err := d.Model(&TeamDriver{}).Where("team_id = ?", teamID).Count(&n).Error; err != nil {
		t.Fatalf("count drivers: %v", err)
	}
	return n
}

func teamPath(id uint) string {
	return "/drivers/" + strconv.FormatUint(uint64(id), 10)
}

func TestDriverDisplayName(t *testing.T) {
	for _, tc := range []struct {
		d    TeamDriver
		want string
	}{
		{TeamDriver{Number: 3}, "Driver #3"},
		{TeamDriver{Number: 3, Name: "   "}, "Driver #3"},
		{TeamDriver{Number: 1, Name: " Alex "}, "Alex"},
	} {
		if got := tc.d.DisplayName(); got != tc.want {
			t.Errorf("DisplayName(%+v) = %q, want %q", tc.d, got, tc.want)
		}
	}
}

func TestSetDriverCount(t *testing.T) {
	m, d := newTestModule(t)
	tm := teamByNumber(t, d)
	ctx := context.Background()

	if err := m.setDriverCount(ctx, tm.ID, 3); err != nil {
		t.Fatalf("setDriverCount 3: %v", err)
	}
	if got := numbers(driversOf(t, m, tm.ID)); !equalInts(got, []int{1, 2, 3}) {
		t.Fatalf("roster = %v, want 1..3", got)
	}

	// A named survivor keeps its name when the count shrinks.
	if err := d.Model(&TeamDriver{}).Where("team_id = ? AND number = 2", tm.ID).Update("name", "Alex").Error; err != nil {
		t.Fatalf("name driver: %v", err)
	}
	if err := m.setDriverCount(ctx, tm.ID, 2); err != nil {
		t.Fatalf("setDriverCount 2: %v", err)
	}
	ds := driversOf(t, m, tm.ID)
	if !equalInts(numbers(ds), []int{1, 2}) || ds[1].Name != "Alex" {
		t.Fatalf("roster = %+v, want 1..2 with #2 still Alex", ds)
	}

	if err := m.setDriverCount(ctx, tm.ID, 99); err != nil {
		t.Fatalf("setDriverCount 99: %v", err)
	}
	if got := len(driversOf(t, m, tm.ID)); got != maxDrivers {
		t.Errorf("roster size = %d, want clamped to %d", got, maxDrivers)
	}
	for _, n := range []int{0, -4} {
		if err := m.setDriverCount(ctx, tm.ID, n); err != nil {
			t.Fatalf("setDriverCount %d: %v", n, err)
		}
		if got := storedCount(t, d, tm.ID); got != minDrivers {
			t.Errorf("count %d stored %d drivers, want clamped to %d", n, got, minDrivers)
		}
	}
}

func TestDriverNumberUnique(t *testing.T) {
	_, d := newTestModule(t)
	tm := teamByNumber(t, d)
	if err := d.Create(&TeamDriver{TeamID: tm.ID, Number: 1}).Error; err != nil {
		t.Fatalf("create driver: %v", err)
	}
	if err := d.Create(&TeamDriver{TeamID: tm.ID, Number: 1}).Error; err == nil {
		t.Error("a second driver #1 on the same team must be refused")
	}
}

func TestDriverRosterCapability(t *testing.T) {
	m, d := newTestModule(t)
	tm := teamByNumber(t, d)
	if err := m.setDriverCount(context.Background(), tm.ID, 3); err != nil {
		t.Fatalf("setDriverCount: %v", err)
	}
	if err := d.Model(&TeamDriver{}).Where("team_id = ? AND number = 3", tm.ID).Update("name", "Sam").Error; err != nil {
		t.Fatalf("name driver: %v", err)
	}

	provider, ok := modules.GetDriverRoster()
	if !ok {
		t.Fatal("BEST must register a driver roster")
	}
	rosters, err := provider.TeamDrivers(context.Background())
	if err != nil {
		t.Fatalf("TeamDrivers: %v", err)
	}
	want := []modules.Driver{
		{Number: 1, Name: "Driver #1"},
		{Number: 2, Name: "Driver #2"},
		{Number: 3, Name: "Sam", Named: true},
	}
	got := rosters[tm.ID]
	if len(got) != len(want) {
		t.Fatalf("roster = %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("driver %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestDriversPages(t *testing.T) {
	m, d := newTestModule(t)
	tm := teamByNumber(t, d)
	staff := grantContext(PermissionDrivers)

	w := serve(t, m, staff, http.MethodPost, teamPath(tm.ID)+"/count", url.Values{"count": {"2"}})
	if w.Code != http.StatusSeeOther {
		t.Fatalf("set count = %d, want 303: %s", w.Code, w.Body.String())
	}
	if got := numbers(driversOf(t, m, tm.ID)); !equalInts(got, []int{1, 2}) {
		t.Fatalf("roster = %v, want 1..2", got)
	}

	w = serve(t, m, staff, http.MethodGet, "/drivers/", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("list = %d, want 200", w.Code)
	}
	if body := w.Body.String(); !strings.Contains(body, "Test Team") || !strings.Contains(body, "Driver #1, Driver #2") {
		t.Errorf("list page missing the team or its roster: %s", body)
	}

	// Names save, a whitespace name falls back, and Add keeps the names
	// typed alongside it.
	w = serve(t, m, staff, http.MethodPost, teamPath(tm.ID), url.Values{
		"name_1": {"  Alex  "},
		"name_2": {"   "},
		"action": {"add"},
	})
	if w.Code != http.StatusSeeOther {
		t.Fatalf("add = %d, want 303: %s", w.Code, w.Body.String())
	}
	ds := driversOf(t, m, tm.ID)
	if !equalInts(numbers(ds), []int{1, 2, 3}) {
		t.Fatalf("roster = %v, want 1..3", numbers(ds))
	}
	if ds[0].Name != "Alex" || ds[1].DisplayName() != "Driver #2" {
		t.Errorf("names = %q, %q; want Alex and the Driver #2 fallback", ds[0].Name, ds[1].DisplayName())
	}

	w = serve(t, m, staff, http.MethodGet, teamPath(tm.ID), nil)
	if body := w.Body.String(); w.Code != http.StatusOK || !strings.Contains(body, `value="Alex"`) || !strings.Contains(body, `placeholder="Driver #3"`) {
		t.Errorf("team page = %d, missing the saved name or placeholder: %s", w.Code, body)
	}

	// Remove only ever drops the highest number.
	w = serve(t, m, staff, http.MethodPost, teamPath(tm.ID), url.Values{"action": {"remove"}})
	if w.Code != http.StatusSeeOther {
		t.Fatalf("remove = %d, want 303", w.Code)
	}
	ds = driversOf(t, m, tm.ID)
	if !equalInts(numbers(ds), []int{1, 2}) || ds[0].Name != "Alex" {
		t.Errorf("roster after remove = %+v, want 1..2 with Alex kept", ds)
	}

	// A count that is not a number writes nothing.
	serve(t, m, staff, http.MethodPost, teamPath(tm.ID)+"/count", url.Values{"count": {"lots"}})
	if got := len(driversOf(t, m, tm.ID)); got != 2 {
		t.Errorf("roster size = %d after a bad count, want 2", got)
	}
}

// TestDriversPermissions verifies check-in staff with BEST:DRIVERS
// reach the rosters and nothing else, BEST:ADMIN still reaches them,
// and a user with neither is turned away without writing.
func TestDriversPermissions(t *testing.T) {
	m, d := newTestModule(t)
	tm := teamByNumber(t, d)

	staff := grantContext(PermissionDrivers)
	for _, target := range []string{"/scores/", "/awards"} {
		if w := serve(t, m, staff, http.MethodGet, target, nil); w.Code != http.StatusForbidden {
			t.Errorf("BEST:DRIVERS GET %s = %d, want 403", target, w.Code)
		}
	}
	if w := serve(t, m, staff, http.MethodGet, teamPath(tm.ID), nil); w.Code != http.StatusOK {
		t.Errorf("BEST:DRIVERS team page = %d, want 200", w.Code)
	}

	admin := grantContext(PermissionAdmin)
	if w := serve(t, m, admin, http.MethodGet, "/drivers/", nil); w.Code != http.StatusOK {
		t.Errorf("BEST:ADMIN drivers list = %d, want 200", w.Code)
	}

	nobody := grantContext()
	if w := serve(t, m, nobody, http.MethodGet, "/drivers/", nil); w.Code != http.StatusForbidden {
		t.Errorf("no grant drivers list = %d, want 403", w.Code)
	}
	if w := serve(t, m, nobody, http.MethodPost, teamPath(tm.ID)+"/count", url.Values{"count": {"3"}}); w.Code != http.StatusForbidden {
		t.Errorf("no grant set count = %d, want 403", w.Code)
	}
	if got := storedCount(t, d, tm.ID); got != 0 {
		t.Errorf("%d drivers stored after a refused write, want 0", got)
	}
}

// TestDriversNavChild verifies the Drivers entry is offered to staff
// holding only BEST:DRIVERS.
func TestDriversNavChild(t *testing.T) {
	m, _ := newTestModule(t)
	var drivers *web.NavChild
	for _, e := range m.NavList("/ui/mod/best") {
		for i, c := range e.Children {
			if c.Text == "Drivers" {
				drivers = &e.Children[i]
			}
		}
	}
	if drivers == nil {
		t.Fatal("no Drivers nav child")
	}
	if drivers.Permission != (web.Permission{Module: ModuleName, Grant: PermissionDrivers}) {
		t.Errorf("Drivers nav permission = %+v, want BEST:DRIVERS", drivers.Permission)
	}
	if drivers.Target != "/ui/mod/best/drivers" {
		t.Errorf("Drivers nav target = %q", drivers.Target)
	}
}

// TestDefaultRoster verifies a team nobody has edited reads as five
// unnamed drivers everywhere, without any rows being written, and that
// the first edit stores the default before applying the change.
func TestDefaultRoster(t *testing.T) {
	m, d := newTestModule(t)
	tm := teamByNumber(t, d)
	staff := grantContext(PermissionDrivers)

	provider, ok := modules.GetDriverRoster()
	if !ok {
		t.Fatal("BEST must register a driver roster")
	}
	rosters, err := provider.TeamDrivers(context.Background())
	if err != nil {
		t.Fatalf("TeamDrivers: %v", err)
	}
	got := rosters[tm.ID]
	if len(got) != defaultDrivers {
		t.Fatalf("default roster = %+v, want %d drivers", got, defaultDrivers)
	}
	for i, dr := range got {
		if dr.Number != i+1 || dr.Named || dr.Name != "Driver #"+strconv.Itoa(i+1) {
			t.Errorf("default driver %d = %+v", i, dr)
		}
	}

	w := serve(t, m, staff, http.MethodGet, "/drivers/", nil)
	if body := w.Body.String(); !strings.Contains(body, `value="5"`) || !strings.Contains(body, "Driver #1, Driver #2, Driver #3, Driver #4, Driver #5") {
		t.Errorf("list page does not show the default roster: %s", body)
	}
	if n := storedCount(t, d, tm.ID); n != 0 {
		t.Fatalf("reading the default stored %d rows, want 0", n)
	}

	// Naming a driver on a default roster stores all five with the name.
	w = serve(t, m, staff, http.MethodPost, teamPath(tm.ID), url.Values{"name_3": {"Sam"}, "action": {"save"}})
	if w.Code != http.StatusSeeOther {
		t.Fatalf("save = %d, want 303: %s", w.Code, w.Body.String())
	}
	ds := driversOf(t, m, tm.ID)
	if storedCount(t, d, tm.ID) != defaultDrivers || ds[2].Name != "Sam" {
		t.Errorf("roster after naming = %+v, want five stored with #3 Sam", ds)
	}
}

// TestRemoveKeepsOneDriver verifies the last driver cannot be removed.
func TestRemoveKeepsOneDriver(t *testing.T) {
	m, d := newTestModule(t)
	tm := teamByNumber(t, d)
	staff := grantContext(PermissionDrivers)
	if err := m.setDriverCount(context.Background(), tm.ID, 1); err != nil {
		t.Fatalf("setDriverCount: %v", err)
	}

	w := serve(t, m, staff, http.MethodGet, teamPath(tm.ID), nil)
	if strings.Contains(w.Body.String(), "Remove Last Driver") {
		t.Error("a one-driver roster must not offer Remove")
	}
	serve(t, m, staff, http.MethodPost, teamPath(tm.ID), url.Values{"action": {"remove"}})
	if n := storedCount(t, d, tm.ID); n != 1 {
		t.Errorf("%d drivers stored after removing the last one, want 1", n)
	}
}

// TestDriversBetaOff verifies driver rosters stay out of the way unless
// EnvDrivers turns them on: no provider for the game module, no nav
// child, and no roster routes.
func TestDriversBetaOff(t *testing.T) {
	m, d := newTestModuleDrivers(t, false)
	tm := teamByNumber(t, d)

	if _, ok := modules.GetDriverRoster(); ok {
		t.Error("a disabled module registered a driver roster")
	}
	for _, e := range m.NavList("/ui/mod/best") {
		for _, c := range e.Children {
			if c.Text == "Drivers" {
				t.Error("Drivers nav child shown with the beta off")
			}
		}
	}
	admin := grantContext(PermissionAdmin)
	for _, p := range []string{"/drivers", teamPath(tm.ID)} {
		if w := serve(t, m, admin, http.MethodGet, p, nil); w.Code != http.StatusNotFound {
			t.Errorf("GET %s = %d with the beta off, want 404", p, w.Code)
		}
	}
	if w := serve(t, m, admin, http.MethodGet, "/scores", nil); w.Code != http.StatusOK {
		t.Errorf("scores page = %d with the drivers beta off, want 200", w.Code)
	}
}

// TestDriversEnabledParsing verifies only a true boolean turns the beta
// on and anything else, including a typo, leaves it off.
func TestDriversEnabledParsing(t *testing.T) {
	for v, want := range map[string]bool{
		"": false, "0": false, "false": false, "nope": false,
		"1": true, "true": true, " TRUE ": true,
	} {
		t.Setenv(EnvDrivers, v)
		if got := driversEnabled(); got != want {
			t.Errorf("%s=%q: enabled = %v, want %v", EnvDrivers, v, got, want)
		}
	}
}
