package best

import (
	"testing"

	"github.com/gizmo-platform/gameday/modules/game"
	"github.com/gizmo-platform/gameday/modules/team"
)

// TestWildcardRoleRegistered verifies linking the BEST module
// registers its Wildcard role with the game module's role registry, so
// setup files may tag a phase with Role: Wildcard.
func TestWildcardRoleRegistered(t *testing.T) {
	if !game.ValidPhaseRole(RoleWildcard) {
		t.Errorf("role %q not registered with the game module", RoleWildcard)
	}
}

// TestParticipationRolesRegistered verifies linking the BEST module
// registers its participation roles with the team module's registry, so
// cloud rosters and onsite forms offer them in both scopes.
func TestParticipationRolesRegistered(t *testing.T) {
	for _, role := range []team.ParticipationRole{
		ParticipationRoleRookieBowl,
		ParticipationRoleInnovationLeague,
	} {
		if !team.ValidParticipationRole(role) {
			t.Errorf("role %q not registered with the team module", role)
		}
	}
}
