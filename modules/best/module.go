package best

import (
	"context"
	"embed"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"strconv"
	"strings"

	"github.com/flosch/pongo2/v6"
	"github.com/go-chi/chi/v5"
	"gorm.io/gorm"

	"github.com/gizmo-platform/gameday/modules"
	"github.com/gizmo-platform/gameday/modules/game"
	"github.com/gizmo-platform/gameday/modules/team"
	"github.com/gizmo-platform/gameday/pkg/db"
	"github.com/gizmo-platform/gameday/pkg/web"
)

const (
	ModuleName = "BEST"

	PermissionAdmin = "ADMIN"

	// PermissionDrivers lets check-in staff maintain driver rosters
	// without seeing scores or awards.  BEST:ADMIN covers it through
	// the usual module-admin escalation.
	PermissionDrivers = "DRIVERS"

	// RoleWildcard is the phase role BEST uses to find the wildcard
	// phase's rankings.  It is registered with the game module's role
	// registry from init(), since wildcard semantics belong to BEST,
	// not to the game module.
	RoleWildcard game.PhaseRole = "Wildcard"

	// ParticipationRoleRookieBowl and ParticipationRoleInnovationLeague
	// are participation roles for events that run split championships.
	// They are registered with the team module's participation-role
	// registry from init(), and the cloud entrypoint links BEST so the
	// vocabulary is identical in both scopes even though the module
	// itself only loads onsite.
	ParticipationRoleRookieBowl       team.ParticipationRole = "RookieBowl"
	ParticipationRoleInnovationLeague team.ParticipationRole = "InnovationLeague"
)

// EnvDrivers turns on driver rosters, a beta feature: the roster
// pages, the rotation provider and with it every driver shown on a
// schedule or plate.  Off unless set to a true value ("1", "true", ...).
const EnvDrivers = "GAMEDAY_BEST_DRIVERS"

// driversEnabled reads EnvDrivers.  Anything that is not a recognised
// boolean leaves the feature off, with a warning so a typo is visible.
func driversEnabled() bool {
	v := strings.TrimSpace(os.Getenv(EnvDrivers))
	if v == "" {
		return false
	}
	on, err := strconv.ParseBool(v)
	if err != nil {
		slog.Warn("Unrecognised value, driver rosters stay disabled", "var", EnvDrivers, "value", v)
		return false
	}
	return on
}

//go:embed ui/*
var efs embed.FS

// GameModule is the subset of the game module the BEST module needs:
// whether any phase in the game is division aware, which drives
// whether the awards are ranked per division or overall, and the
// rankings of phases carrying a given role.
type GameModule interface {
	DivisionAware() bool
	PhaseRankings(ctx context.Context, role game.PhaseRole, frozenOnly bool) ([]game.PhaseRanking, error)
}

type Module struct {
	r  chi.Router
	db *db.DB
	ws *web.Server

	gm GameModule
	rs RotationSource

	// drivers is whether the driver roster beta is on (EnvDrivers).
	drivers bool

	basePath string

	// cloud is whether this instance was built for the cloud scope,
	// where the module serves nothing yet (see New).
	cloud bool
}

// New builds the module.  In the cloud scope it is deliberately inert: no
// routes, nav, permissions, tables, advancement filter, tie-breaker or
// driver roster provider, so loading it there changes nothing until the
// cloud scope is built out.  Its init()-registered vocabularies (roles and
// static divisions) do not depend on New and are unaffected.
func New(scope string, db *db.DB, ws *web.Server, deps modules.ModuleDeps) *Module {
	m := &Module{
		r:  chi.NewRouter(),
		db: db,
		ws: ws,

		drivers: driversEnabled(),
		cloud:   scope == "cloud",
	}
	if m.cloud {
		m.drivers = false
		return m
	}

	if gm, ok := deps["game"].(GameModule); ok {
		m.gm = gm
	}
	if rs, ok := deps["game"].(RotationSource); ok {
		m.rs = rs
	}

	if m.ws != nil {
		for _, p := range []string{PermissionAdmin, PermissionDrivers} {
			if err := m.ws.InstallPermission(context.Background(), ModuleName, p); err != nil {
				return nil
			}
		}
	}

	nb := &NotebookAdvancement{db: db}
	game.RegisterAdvancementFilter(nb.Name(), nb)
	unifiedTieBreaker = nb.TieBreaker
	registerTieBreaker()
	// Only a module with a database can serve rosters; lint builds the
	// module with nil arguments just to register its names.  With the
	// beta off, clearing the registry is what removes drivers from the
	// game module's sheets, grid and plates.
	if db != nil {
		if m.drivers {
			modules.RegisterDriverRoster(driverRoster{m: m})
		} else {
			modules.RegisterDriverRoster(nil)
		}
	}

	pAdmin := web.Permission{Module: ModuleName, Grant: PermissionAdmin}
	pDrivers := web.Permission{Module: ModuleName, Grant: PermissionDrivers}

	// The driver rosters sit outside the admin group below, whose
	// RequirePermission(pAdmin) would otherwise turn away check-in
	// staff holding only BEST:DRIVERS.  With the beta off they are not
	// mounted at all.
	if m.drivers {
		m.mountDrivers(pDrivers)
	}

	m.r.Route("/", func(r chi.Router) {
		r.Use(m.ws.RequirePermission(pAdmin))

		r.Route("/scores", func(r chi.Router) {
			r.Get("/", m.ws.GuardRoute(pAdmin, m.uiViewScores))
			r.Post("/{id}/{field}", m.ws.GuardRoute(pAdmin, m.uiViewScoreSet))
			r.Get("/import", m.ws.GuardRoute(pAdmin, m.uiViewImportScores))
			r.Post("/import", m.ws.GuardRoute(pAdmin, m.uiViewImportScoresSubmit))
		})

		r.Get("/awards", m.ws.GuardRoute(pAdmin, m.uiViewAwards))
	})

	return m
}

func (m *Module) mountDrivers(pDrivers web.Permission) {
	m.r.Route("/drivers", func(r chi.Router) {
		r.Get("/", m.ws.GuardRoute(pDrivers, m.uiViewDrivers))
		// Temporary 2026 XLSX importer, see xlsx_import.go.
		r.Get("/import", m.ws.GuardRoute(pDrivers, m.uiViewDriversImport))
		r.Post("/import", m.ws.GuardRoute(pDrivers, m.uiViewDriversImportPreview))
		r.Post("/import/apply", m.ws.GuardRoute(pDrivers, m.uiViewDriversImportApply))
		r.Get("/{team_id}", m.ws.GuardRoute(pDrivers, m.uiViewDriversTeam))
		r.Post("/{team_id}", m.ws.GuardRoute(pDrivers, m.uiViewDriversTeamSubmit))
		r.Post("/{team_id}/count", m.ws.GuardRoute(pDrivers, m.uiViewDriversSetCount))
		r.Post("/{team_id}/deactivate", m.ws.GuardRoute(pDrivers, m.uiViewDriversSetActive(false)))
		r.Post("/{team_id}/reactivate", m.ws.GuardRoute(pDrivers, m.uiViewDriversSetActive(true)))
	})
}

func (m *Module) Router() chi.Router {
	return m.r
}

func (m *Module) Migrate() error {
	if m.cloud {
		return nil
	}
	if err := m.db.AutoMigrate(
		ScoreType{},
		TeamScoreValue{},
		TeamDriver{},
		DriverAnchor{},
	); err != nil {
		return err
	}

	defaults := []ScoreType{
		{Key: "notebook", Name: "Notebook", Max: 300, Order: 1},
		{Key: "marketing", Name: "Marketing", Max: 250, Order: 2},
		{Key: "poster", Name: "Poster", Max: 100, Order: 3},
		{Key: "video", Name: "Video", Max: 100, Order: 4},
	}

	for _, dt := range defaults {
		existing, err := gorm.G[ScoreType](m.db.DB).Where(&ScoreType{Key: dt.Key}).First(context.Background())
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if existing.ID == 0 {
			if err := m.db.Create(&dt).Error; err != nil {
				return err
			}
		} else if existing.Name != dt.Name || existing.Max != dt.Max || existing.Order != dt.Order {
			if err := m.db.Model(&existing).Updates(map[string]any{"name": dt.Name, "max": dt.Max, "order": dt.Order}).Error; err != nil {
				return err
			}
		}
	}

	return nil
}

func (m *Module) TemplateLoader() pongo2.TemplateLoader {
	if m.ws != nil && m.ws.TemplateDebug() {
		return web.DebugTemplateLoader("modules/best/ui/p2", efs)
	}
	sub, _ := fs.Sub(efs, "ui/p2")
	return pongo2.NewFSLoader(sub)
}

func (m *Module) NavList(prefix string) []web.NavElement {
	m.basePath = prefix
	if m.cloud {
		return nil
	}

	children := []web.NavChild{{
		Text:       "Scores",
		Target:     path.Join(prefix, "/scores"),
		Permission: web.Permission{Module: ModuleName, Grant: PermissionAdmin},
	}, {
		Text:       "Awards",
		Target:     path.Join(prefix, "/awards"),
		Permission: web.Permission{Module: ModuleName, Grant: PermissionAdmin},
	}, {
		Text:       "Bulk Import",
		Target:     path.Join(prefix, "/scores/import"),
		Permission: web.Permission{Module: ModuleName, Grant: PermissionAdmin},
	}}
	if m.drivers {
		children = append(children, web.NavChild{
			Text:       "Drivers",
			Target:     path.Join(prefix, "/drivers"),
			Permission: web.Permission{Module: ModuleName, Grant: PermissionDrivers},
		})
	}
	return []web.NavElement{{Text: "BEST", Children: children}}
}
