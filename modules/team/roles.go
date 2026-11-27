package team

import (
	"fmt"
	"slices"
)

// ParticipationRole tags a team's competitive standing within a
// contest. It is deliberately orthogonal to the game module's
// PhaseRole: a PhaseRole names what a phase is for, a ParticipationRole
// names how a team competes. A role is informational everywhere except
// inside advancement filters: no screen, plate, scoreboard, or award
// consults it, so a team tagged with a role still plays, scores, and
// appears normally unless a phase's AdvancementFilters explicitly act
// on the role.
//
// The role is authored per contest on the cloud's roster
// (ContestRoster.Role), travels to onsite servers on the roster wire,
// and lands on the onsite team row, where operators can edit it.
type ParticipationRole string

// Roles registered by the team module itself. These cover the standard
// standings modifiers; other modules can register their own roles from
// their init() functions, mirroring the game module's phase-role
// registry.
const (
	RoleExhibition   ParticipationRole = "Exhibition"
	RoleNonAdvancing ParticipationRole = "NonAdvancing"
)

// StandardRoleToken is the display spelling of the empty role. The
// empty string is what stores and travels the wire; "Standard" is what
// dropdowns show and filter rules name for the default state. It is
// deliberately absent from the registry, exactly as the empty role is
// absent from the phase-role registry: it means "no role assigned".
const StandardRoleToken = "Standard"

// participationRoles is the global role registry. The empty role is
// deliberately absent: it means "no role assigned" and is accepted by
// ValidParticipationRole, but it is not a registerable role.
var participationRoles = map[ParticipationRole]struct{}{
	RoleExhibition:   {},
	RoleNonAdvancing: {},
}

// RegisterParticipationRole adds a role to the global registry.
// Modules call this from their init() function. Panics if the role is
// empty or already registered: roles are a fixed vocabulary, so a
// collision is always a bug. This is deliberately stricter than
// RegisterAdvancementFilter, which only logs and overwrites.
func RegisterParticipationRole(role ParticipationRole) {
	if role == "" {
		panic("participation role must not be empty")
	}
	if _, dup := participationRoles[role]; dup {
		panic(fmt.Sprintf("participation role %q already registered", role))
	}
	participationRoles[role] = struct{}{}
}

// ValidParticipationRole reports whether role is registered. The empty
// role is always valid and means "no role assigned"; an unregistered
// non-empty role is invalid, is rejected by form handlers, and fails
// the ParticipationRole advancement filter's rule lint.
func ValidParticipationRole(role ParticipationRole) bool {
	if role == "" {
		return true
	}
	_, ok := participationRoles[role]
	return ok
}

// ParticipationRoles returns the registered roles in sorted order for
// deterministic display and lint output. The empty role is not
// included.
func ParticipationRoles() []ParticipationRole {
	out := make([]ParticipationRole, 0, len(participationRoles))
	for role := range participationRoles {
		out = append(out, role)
	}
	slices.Sort(out)
	return out
}

// normalizeImportedRole resolves a role token arriving on an import
// row (CSV column or cloud roster wire). The Standard token becomes
// the empty role; any other value is stored verbatim even when it is
// not in the registry, because imports come from upstream systems with
// their own vocabulary and roles are inert tags only advancement
// filters interpret. A typo is harmless, silently dropping an
// operator's work is not.
func normalizeImportedRole(name string) ParticipationRole {
	if name == StandardRoleToken {
		return ""
	}
	return ParticipationRole(name)
}

// ParseParticipationRole resolves a name typed or posted by an
// operator (or named in a filter rule) to a role. The empty string and
// the literal StandardRoleToken ("Standard") both resolve to the empty
// role, which is the default state; every other name must be a
// registered role. An unresolvable name yields ok=false so the caller
// decides between clamping (import paths) and refusing (form handlers
// and rule lint).
func ParseParticipationRole(name string) (ParticipationRole, bool) {
	if name == "" || name == StandardRoleToken {
		return "", true
	}
	role := ParticipationRole(name)
	if !ValidParticipationRole(role) {
		return "", false
	}
	return role, true
}
