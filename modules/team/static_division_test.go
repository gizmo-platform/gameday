package team

import (
	"context"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/gizmo-platform/gameday/pkg/db"
	"github.com/gizmo-platform/gameday/pkg/web"
)

// withRegistered swaps the process-wide static division registry for the
// test's duration.
func withRegistered(t *testing.T, divs ...Division) {
	t.Helper()
	saved := registeredDivisions
	registeredDivisions = divs
	t.Cleanup(func() { registeredDivisions = saved })
}

// newStaticTestModule builds a module on Postgres when GAMEDAY_TEST_PG_DSN
// is set (which enforces foreign keys), SQLite otherwise.  Migrate is NOT
// run, so the caller can stage rows first.
func newStaticTestModule(t *testing.T) (*Module, *db.DB) {
	t.Helper()
	var (
		d   *db.DB
		err error
	)
	if dsn := os.Getenv("GAMEDAY_TEST_PG_DSN"); dsn != "" {
		d, err = db.New(db.WithDriver(db.DriverPostgres), db.WithDSN(dsn))
		if err == nil {
			for _, q := range []string{"DROP SCHEMA public CASCADE", "CREATE SCHEMA public"} {
				if err = d.Raw().Exec(q).Error; err != nil {
					break
				}
			}
		}
	} else {
		t.Setenv("GAMEDAY_DB", t.TempDir()+"/test.db")
		d, err = db.New()
	}
	if err != nil {
		t.Fatalf("db: %v", err)
	}
	ws, err := web.NewServer(web.WithDB(d))
	if err != nil {
		t.Fatalf("web.NewServer: %v", err)
	}
	m := New("cloud", d, ws, nil)
	ws.AddTemplateLoader(m.TemplateLoader())
	return m, d
}

func divisionByName(t *testing.T, d *db.DB, name string) []Division {
	t.Helper()
	var rows []Division
	if err := d.Raw().Where("name = ?", name).Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	return rows
}

func TestRegisterStaticDivisionRejects(t *testing.T) {
	withRegistered(t, Division{ID: 10, Name: "X"})
	for name, div := range map[string]Division{
		"zero id":        {Name: "Y"},
		"dynamic id":     {ID: DynamicDivisionStartID, Name: "Y"},
		"duplicate id":   {ID: 10, Name: "Y"},
		"duplicate name": {ID: 11, Name: "X"},
		"no name":        {ID: 12},
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%s: no panic", name)
				}
			}()
			RegisterStaticDivision(div)
		}()
	}
}

func TestStaticDivisionsSeedWithFixedIDs(t *testing.T) {
	withRegistered(t, Division{ID: 2, Name: "Collegiate"}, Division{ID: 10, Name: "UIL-L"})
	m, d := newStaticTestModule(t)
	for i := 0; i < 2; i++ { // twice: a restart changes nothing
		if err := m.Migrate(); err != nil {
			t.Fatalf("Migrate: %v", err)
		}
	}
	for name, id := range map[string]uint{"Collegiate": 2, "UIL-L": 10} {
		rows := divisionByName(t, d, name)
		if len(rows) != 1 || rows[0].ID != id || !rows[0].Static {
			t.Errorf("%s = %+v, want one static row at ID %d", name, rows, id)
		}
	}
	// Open keeps clear of the pinned IDs, and new divisions start at 100+.
	if open := divisionByName(t, d, "Open"); len(open) != 1 || open[0].ID == 2 || open[0].ID == 10 {
		t.Errorf("Open = %+v", open)
	}
}

// TestStaticDivisionAdoptsDynamicRow covers a database that created the
// division before it was registered: the row moves to the fixed ID and
// every reference follows it.
func TestStaticDivisionAdoptsDynamicRow(t *testing.T) {
	m, d := newStaticTestModule(t)
	if err := m.Migrate(); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	old := Division{Name: "UIL-L"}
	if err := d.Raw().Create(&old).Error; err != nil {
		t.Fatal(err)
	}
	if old.ID < DynamicDivisionStartID {
		t.Fatalf("setup: dynamic division got ID %d", old.ID)
	}
	region := Region{Name: "R"}
	if err := d.Raw().Create(&region).Error; err != nil {
		t.Fatal(err)
	}
	tm := Team{Name: "Robo", Number: 7, DivisionID: old.ID, RegionID: region.ID}
	if err := d.Raw().Create(&tm).Error; err != nil {
		t.Fatal(err)
	}
	grp := PackGroup{Name: "G"}
	if err := d.Raw().Create(&grp).Error; err != nil {
		t.Fatal(err)
	}
	if err := d.Raw().Create(&PackGroupMember{PackGroupID: grp.ID, DivisionID: old.ID}).Error; err != nil {
		t.Fatal(err)
	}

	withRegistered(t, Division{ID: 10, Name: "UIL-L"})
	if err := m.Migrate(); err != nil {
		t.Fatalf("Migrate after registering: %v", err)
	}

	rows := divisionByName(t, d, "UIL-L")
	if len(rows) != 1 || rows[0].ID != 10 || !rows[0].Static {
		t.Fatalf("UIL-L = %+v, want one static row at 10", rows)
	}
	var got Team
	if err := d.Raw().First(&got, tm.ID).Error; err != nil || got.DivisionID != 10 {
		t.Errorf("team division = %d (%v), want 10", got.DivisionID, err)
	}
	var mem PackGroupMember
	if err := d.Raw().Where("pack_group_id = ?", grp.ID).First(&mem).Error; err != nil || mem.DivisionID != 10 {
		t.Errorf("pack membership division = %d (%v), want 10", mem.DivisionID, err)
	}
	var n int64
	d.Raw().Model(&Division{}).Where("id = ?", old.ID).Count(&n)
	if n != 0 {
		t.Errorf("old row %d still exists", old.ID)
	}
	// Nothing left over from the move, and the next dynamic ID is unaffected.
	if rows := divisionByName(t, d, "UIL-L (moving "+itoa(old.ID)+")"); len(rows) != 0 {
		t.Errorf("temporary row left behind: %+v", rows)
	}
}

func itoa(u uint) string { return strconv.FormatUint(uint64(u), 10) }

func TestStaticDivisionIDHeldByOtherNameFails(t *testing.T) {
	m, d := newStaticTestModule(t)
	if err := m.Migrate(); err != nil {
		t.Fatal(err)
	}
	if err := d.Raw().Create(&Division{ID: 10, Name: "Squatter"}).Error; err != nil {
		t.Fatal(err)
	}
	withRegistered(t, Division{ID: 10, Name: "UIL-L"})
	if err := m.Migrate(); err == nil || !strings.Contains(err.Error(), "Squatter") {
		t.Errorf("Migrate = %v, want an error naming the squatter", err)
	}
}

func TestEditingStaticDivision(t *testing.T) {
	withRegistered(t, Division{ID: 10, Name: "UIL-L"})
	m, d := newStaticTestModule(t)
	if err := m.Migrate(); err != nil {
		t.Fatal(err)
	}
	post := func(name string) {
		req := httptest.NewRequest("POST", "/divisions/10/edit", strings.NewReader(url.Values{"division_name": {name}}.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		rc := chi.NewRouteContext()
		rc.URLParams.Add("division_id", "10")
		req = req.WithContext(withRoute(req.Context(), rc))
		m.uiViewUpsertDivision(httptest.NewRecorder(), req)
	}
	post("Renamed")
	if rows := divisionByName(t, d, "UIL-L"); len(rows) != 1 || !rows[0].Static {
		t.Errorf("rename was not refused: %+v", rows)
	}
	post("UIL-L") // an edit that changes nothing must not clear Static
	if rows := divisionByName(t, d, "UIL-L"); len(rows) != 1 || !rows[0].Static {
		t.Errorf("edit cleared Static: %+v", rows)
	}
}

func withRoute(ctx context.Context, rc *chi.Context) context.Context {
	return context.WithValue(ctx, chi.RouteCtxKey, rc)
}
