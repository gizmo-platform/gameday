package best

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/gizmo-platform/gameday/modules"
	"github.com/gizmo-platform/gameday/modules/game"
	"github.com/gizmo-platform/gameday/pkg/db"
)

// seedRotation gives a team one Seeding phase of total matches, the
// first played of them complete and the rest still scheduled, so "now"
// is rotation index played.
func seedRotation(t *testing.T, d *db.DB, teamID uint, played, total int) game.GamePhase {
	t.Helper()
	phase := game.GamePhase{Name: "Seeding", Role: game.RoleSeeding}
	if err := d.Create(&phase).Error; err != nil {
		t.Fatalf("create phase: %v", err)
	}
	for i := 1; i <= total; i++ {
		state := game.MatchStateScheduled
		if i <= played {
			state = game.MatchStateComplete
		}
		p := game.MatchPlacement{PhaseID: phase.ID, TeamID: teamID, Match: i * 2, FieldID: 1, State: state}
		if err := d.Create(&p).Error; err != nil {
			t.Fatalf("create placement: %v", err)
		}
	}
	return phase
}

// driverAt resolves who drives a team's j-th competitive match through
// the registered provider, exactly as the game module does.
func driverAt(t *testing.T, teamID uint, j int) *modules.Driver {
	t.Helper()
	provider, ok := modules.GetDriverRoster()
	if !ok {
		t.Fatal("no driver roster registered")
	}
	ctx := context.Background()
	rosters, err := provider.TeamDrivers(ctx)
	if err != nil {
		t.Fatalf("TeamDrivers: %v", err)
	}
	anchors, err := provider.RotationAnchors(ctx)
	if err != nil {
		t.Fatalf("RotationAnchors: %v", err)
	}
	return modules.DriverAt(j, rosters[teamID], anchors[teamID])
}

func wantDriver(t *testing.T, teamID uint, j, number int, name string) {
	t.Helper()
	d := driverAt(t, teamID, j)
	if d == nil || d.Number != number || d.Name != name {
		t.Errorf("match index %d driver = %+v, want #%d %s", j, d, number, name)
	}
}

// nameDrivers stores the default five drivers with names, so tests can
// follow who is who as numbers slide.
func nameDrivers(t *testing.T, m *Module, teamID uint) {
	t.Helper()
	form := url.Values{"action": {"save"}}
	for i, n := range []string{"Ann", "Bo", "Cy", "Di", "Ed"} {
		form.Set("name_"+strconv.Itoa(i+1), n)
	}
	if w := serve(t, m, grantContext(PermissionDrivers), http.MethodPost, teamPath(teamID), form); w.Code != http.StatusSeeOther {
		t.Fatalf("name drivers = %d: %s", w.Code, w.Body.String())
	}
}

// setActive posts a deactivation (active false) or reactivation.
func setActive(t *testing.T, m *Module, teamID uint, number int, from string, active bool) (int, string) {
	t.Helper()
	action := "/deactivate"
	if active {
		action = "/reactivate"
	}
	w := serve(t, m, grantContext(PermissionDrivers), http.MethodPost, teamPath(teamID)+action,
		url.Values{"number": {strconv.Itoa(number)}, "from": {from}})
	return w.Code, w.Body.String()
}

func deactivate(t *testing.T, m *Module, teamID uint, number int, from string) (int, string) {
	t.Helper()
	return setActive(t, m, teamID, number, from, false)
}

func mustDeactivate(t *testing.T, m *Module, teamID uint, number int, from string) {
	t.Helper()
	if code, body := deactivate(t, m, teamID, number, from); code != http.StatusSeeOther {
		t.Fatalf("deactivate #%d from %s = %d: %s", number, from, code, body)
	}
}

// TestDeactivateMidPhase is the case anchors exist for: five drivers
// on wristbands, seven matches played (Ann Bo Cy Di Ed Ann Bo), Cy due,
// Bo out from now.  Nobody's number changes; Bo is skipped.
func TestDeactivateMidPhase(t *testing.T) {
	m, d := newTestModule(t)
	tm := teamByNumber(t, d)
	seedRotation(t, d, tm.ID, 7, 14)
	nameDrivers(t, m, tm.ID)

	mustDeactivate(t, m, tm.ID, 2, "now")

	ds := driversOf(t, m, tm.ID)
	var got []string
	for _, dr := range ds {
		s := strconv.Itoa(dr.Number) + dr.Name
		if dr.Inactive {
			s += "-"
		}
		got = append(got, s)
	}
	if strings.Join(got, ",") != "1Ann,2Bo-,3Cy,4Di,5Ed" {
		t.Fatalf("roster after deactivation = %v, want 1Ann,2Bo-,3Cy,4Di,5Ed", got)
	}

	wantDriver(t, tm.ID, 1, 2, "Bo") // played matches keep their driver
	wantDriver(t, tm.ID, 6, 2, "Bo")
	wantDriver(t, tm.ID, 7, 3, "Cy") // the driver who was due
	wantDriver(t, tm.ID, 8, 4, "Di")
	wantDriver(t, tm.ID, 9, 5, "Ed")
	wantDriver(t, tm.ID, 10, 1, "Ann")
	wantDriver(t, tm.ID, 11, 3, "Cy") // Bo skipped

	w := serve(t, m, grantContext(PermissionDrivers), http.MethodGet, teamPath(tm.ID)+"?deactivated=2&from=Seeding+match+16", nil)
	assertBody(t, w.Body.String(),
		"Driver #2 is inactive from Seeding match 16",
		`#2 <span class="tag is-warning is-light">Inactive</span>`,
		"Next up: <strong>#3 Cy</strong> (from Seeding match 16)",
		"Reactivate a Driver",
	)
}

// TestDeactivateTheDueDriver verifies taking out the driver who is up
// hands the turn to the next active number, wrapping to the lowest.
func TestDeactivateTheDueDriver(t *testing.T) {
	t.Run("middle", func(t *testing.T) {
		m, d := newTestModule(t)
		tm := teamByNumber(t, d)
		seedRotation(t, d, tm.ID, 7, 12) // Cy due
		nameDrivers(t, m, tm.ID)
		mustDeactivate(t, m, tm.ID, 3, "now")
		wantDriver(t, tm.ID, 7, 4, "Di")
		wantDriver(t, tm.ID, 2, 3, "Cy")
	})
	t.Run("highest", func(t *testing.T) {
		m, d := newTestModule(t)
		tm := teamByNumber(t, d)
		seedRotation(t, d, tm.ID, 4, 12) // Ed due
		nameDrivers(t, m, tm.ID)
		mustDeactivate(t, m, tm.ID, 5, "now")
		wantDriver(t, tm.ID, 4, 1, "Ann")
		wantDriver(t, tm.ID, 3, 4, "Di")
	})
}

// TestDeactivateEffectiveLater verifies a deactivation chosen from a
// later match leaves the matches before it on the old rotation.
func TestDeactivateEffectiveLater(t *testing.T) {
	m, d := newTestModule(t)
	tm := teamByNumber(t, d)
	seedRotation(t, d, tm.ID, 7, 12)
	nameDrivers(t, m, tm.ID)

	mustDeactivate(t, m, tm.ID, 2, "9")
	wantDriver(t, tm.ID, 7, 3, "Cy")
	wantDriver(t, tm.ID, 8, 4, "Di")
	wantDriver(t, tm.ID, 9, 5, "Ed")
	wantDriver(t, tm.ID, 10, 1, "Ann")
	wantDriver(t, tm.ID, 11, 3, "Cy")
}

// TestReactivate verifies a driver comes back in number order, and the
// driver due at the reactivation keeps their turn.
func TestReactivate(t *testing.T) {
	m, d := newTestModule(t)
	tm := teamByNumber(t, d)
	seedRotation(t, d, tm.ID, 7, 14)
	nameDrivers(t, m, tm.ID)

	mustDeactivate(t, m, tm.ID, 2, "now")
	if code, body := setActive(t, m, tm.ID, 2, "9", true); code != http.StatusSeeOther {
		t.Fatalf("reactivate = %d: %s", code, body)
	}
	wantDriver(t, tm.ID, 7, 3, "Cy")
	wantDriver(t, tm.ID, 8, 4, "Di")
	wantDriver(t, tm.ID, 9, 5, "Ed")
	wantDriver(t, tm.ID, 10, 1, "Ann")
	wantDriver(t, tm.ID, 11, 2, "Bo")
	if ds := driversOf(t, m, tm.ID); ds[1].Inactive {
		t.Error("driver #2 still inactive after reactivation")
	}
}

// TestDeactivateRefusals verifies a change effective before an existing
// one is refused naming the match, as are an unknown or already
// inactive driver, a bad effective-from, and the last active driver.
func TestDeactivateRefusals(t *testing.T) {
	m, d := newTestModule(t)
	tm := teamByNumber(t, d)
	seedRotation(t, d, tm.ID, 7, 12)

	mustDeactivate(t, m, tm.ID, 2, "now")
	_, body := deactivate(t, m, tm.ID, 1, "3")
	assertBody(t, body, "a roster change already takes effect from Seeding match 16")
	if ds := driversOf(t, m, tm.ID); ds[0].Inactive {
		t.Error("a refused deactivation was written")
	}

	_, body = deactivate(t, m, tm.ID, 9, "now")
	assertBody(t, body, "the team has no driver #9")
	_, body = deactivate(t, m, tm.ID, 2, "now")
	assertBody(t, body, "driver #2 is already inactive")
	_, body = setActive(t, m, tm.ID, 3, "now", true)
	assertBody(t, body, "driver #3 is already active")
	_, body = deactivate(t, m, tm.ID, 1, "99")
	assertBody(t, body, "unknown effective-from match")

	for _, n := range []int{1, 3, 4} {
		mustDeactivate(t, m, tm.ID, n, "now")
	}
	_, body = deactivate(t, m, tm.ID, 5, "now")
	assertBody(t, body, "at least 1 active driver")
}

// TestRepeatDeactivateSameMatch verifies two deactivations at the same
// match compose into one replaced anchor plus the base.
func TestRepeatDeactivateSameMatch(t *testing.T) {
	m, d := newTestModule(t)
	tm := teamByNumber(t, d)
	seedRotation(t, d, tm.ID, 7, 12)
	nameDrivers(t, m, tm.ID)

	mustDeactivate(t, m, tm.ID, 2, "now")
	mustDeactivate(t, m, tm.ID, 5, "now")
	wantDriver(t, tm.ID, 7, 3, "Cy")
	wantDriver(t, tm.ID, 8, 4, "Di")
	wantDriver(t, tm.ID, 9, 1, "Ann")
	wantDriver(t, tm.ID, 10, 3, "Cy")
	wantDriver(t, tm.ID, 4, 5, "Ed")

	var n int64
	if err := d.Model(&DriverAnchor{}).Where("team_id = ?", tm.ID).Count(&n).Error; err != nil {
		t.Fatalf("count anchors: %v", err)
	}
	if n != 2 {
		t.Errorf("%d anchors, want the base plus one replaced anchor", n)
	}
}

// TestAddNeverReusesANumber verifies Add issues a fresh wristband
// number above every issued one, inactive drivers included.
func TestAddNeverReusesANumber(t *testing.T) {
	m, d := newTestModule(t)
	tm := teamByNumber(t, d)
	mustDeactivate(t, m, tm.ID, 5, "now")
	serve(t, m, grantContext(PermissionDrivers), http.MethodPost, teamPath(tm.ID), url.Values{"action": {"add"}})
	ds := driversOf(t, m, tm.ID)
	if last := ds[len(ds)-1]; last.Number != 6 || last.Inactive {
		t.Errorf("added driver = %+v, want an active #6", last)
	}
	if !ds[4].Inactive {
		t.Error("adding a driver reactivated #5")
	}
}

// TestSizeEditsKeepTheRotation verifies add, remove-last and the
// quick-set count also carry on from the driver who was due instead of
// recomputing j mod N from the first match.
func TestSizeEditsKeepTheRotation(t *testing.T) {
	m, d := newTestModule(t)
	tm := teamByNumber(t, d)
	seedRotation(t, d, tm.ID, 7, 14) // #3 due
	staff := grantContext(PermissionDrivers)

	serve(t, m, staff, http.MethodPost, teamPath(tm.ID), url.Values{"action": {"add"}})
	wantDriver(t, tm.ID, 7, 3, "Driver #3") // plain 7 mod 6 would name #2
	wantDriver(t, tm.ID, 10, 6, "Driver #6")
	wantDriver(t, tm.ID, 6, 2, "Driver #2")

	serve(t, m, staff, http.MethodPost, teamPath(tm.ID), url.Values{"action": {"remove"}})
	wantDriver(t, tm.ID, 7, 3, "Driver #3")

	if err := m.setDriverCount(context.Background(), tm.ID, 2); err != nil {
		t.Fatalf("setDriverCount: %v", err)
	}
	wantDriver(t, tm.ID, 7, 1, "Driver #1") // #3 was cut: wraps to #1
	wantDriver(t, tm.ID, 2, 3, "Driver #3")
}

// TestDeactivateBeforeTheEvent verifies a change with nothing played
// anchors once at the start, with no separate base anchor.
func TestDeactivateBeforeTheEvent(t *testing.T) {
	m, d := newTestModule(t)
	tm := teamByNumber(t, d)
	mustDeactivate(t, m, tm.ID, 2, "now")
	var anchors []DriverAnchor
	if err := d.Where("team_id = ?", tm.ID).Find(&anchors).Error; err != nil {
		t.Fatalf("load anchors: %v", err)
	}
	if len(anchors) != 1 || anchors[0].FromIndex != 0 || anchors[0].Start != 0 {
		t.Errorf("anchors = %+v, want one at index 0 starting on #1", anchors)
	}
	wantDriver(t, tm.ID, 1, 3, "Driver #3")
	wantDriver(t, tm.ID, 4, 1, "Driver #1")
}

func TestParseEffective(t *testing.T) {
	slots := []game.RotationSlot{
		{Index: 0, Started: true},
		{Index: 1, Started: false},
		{Index: 2, Started: false},
	}
	for _, tc := range []struct {
		raw  string
		want int
		ok   bool
	}{
		{"now", 1, true}, {"", 1, true}, {" NOW ", 1, true},
		{"0", 0, true}, {"3", 3, true},
		{"4", 0, false}, {"-1", 0, false}, {"junk", 0, false},
	} {
		got, err := parseEffective(tc.raw, slots)
		if (err == nil) != tc.ok || (tc.ok && got != tc.want) {
			t.Errorf("parseEffective(%q) = %d, %v; want %d ok=%v", tc.raw, got, err, tc.want, tc.ok)
		}
	}
}

func assertBody(t *testing.T, body string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(body, w) {
			t.Errorf("body missing %q", w)
		}
	}
}
