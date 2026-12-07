package best

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/gizmo-platform/gameday/modules"
	"github.com/gizmo-platform/gameday/pkg/db"
	"github.com/gizmo-platform/gameday/pkg/web"
)

// TestCloudScopeIsInert pins that loading BEST in the cloud scope serves
// and registers nothing yet.
func TestCloudScopeIsInert(t *testing.T) {
	t.Setenv(EnvDrivers, "true") // even the beta must not leak into the cloud
	t.Setenv("GAMEDAY_DB", filepath.Join(t.TempDir(), "test.db"))
	d, err := db.New()
	if err != nil {
		t.Fatal(err)
	}
	ws, err := web.NewServer(web.WithDB(d))
	if err != nil {
		t.Fatal(err)
	}

	modules.RegisterDriverRoster(nil)
	m := New("cloud", d, ws, nil)
	if m == nil {
		t.Fatal("New returned nil")
	}
	if err := m.Migrate(); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	if m.NavList("/ui/mod/best") != nil {
		t.Error("cloud scope contributes nav entries")
	}
	if _, ok := modules.GetDriverRoster(); ok {
		t.Error("cloud scope registered a driver roster provider")
	}
	if d.Raw().Migrator().HasTable("best_score_types") {
		t.Error("cloud scope created BEST tables")
	}
	for _, p := range []string{"/scores", "/awards", "/drivers"} {
		rec := httptest.NewRecorder()
		m.Router().ServeHTTP(rec, httptest.NewRequest("GET", p, nil))
		if rec.Code != http.StatusNotFound {
			t.Errorf("GET %s = %d, want 404", p, rec.Code)
		}
	}
}
