package best

import (
	"github.com/gizmo-platform/gameday/modules"
	"github.com/gizmo-platform/gameday/modules/game"
	"github.com/gizmo-platform/gameday/modules/team"
	"github.com/gizmo-platform/gameday/pkg/db"
	"github.com/gizmo-platform/gameday/pkg/web"
)

func init() {
	modules.Register(modules.ModuleInfo{
		Name:         "best",
		Scopes:       []string{"onsite", "cloud"},
		Dependencies: []string{"game"},
		Required:     false,
		Factory: func(scope string, db *db.DB, server *web.Server, deps modules.ModuleDeps) modules.Web {
			return New(scope, db, server, deps)
		},
	})

	// Register the wildcard phase role with the game module's role
	// registry so setup files can tag a phase as the wildcard phase.
	game.RegisterPhaseRole(RoleWildcard)

	// Register BEST's participation roles with the team module's
	// registry so cloud rosters and onsite forms offer them in every
	// scope that links this package.
	team.RegisterParticipationRole(ParticipationRoleRookieBowl)
	team.RegisterParticipationRole(ParticipationRoleInnovationLeague)

	// BEST's contracted divisions, pinned to fixed IDs so they cannot be
	// overwritten, renamed or deleted, and so every instance (cloud and
	// onsite) agrees on them.  Registered here rather than from New() so
	// they are guaranteed in the cloud scope too, where this module is
	// linked but not yet loaded.
	for _, d := range []team.Division{
		{ID: 2, Name: "Collegiate"},
		{ID: 10, Name: "UIL-L"},
		{ID: 11, Name: "UIL-M"},
		{ID: 12, Name: "UIL-S"},
	} {
		team.RegisterStaticDivision(d)
	}
}
