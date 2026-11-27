package team

import (
	"slices"
	"testing"
)

func mustPanic(t *testing.T, name string, f func()) {
	t.Helper()
	defer func() {
		if r := recover(); r == nil {
			t.Errorf("%s: expected panic", name)
		}
	}()
	f()
}

func TestBuiltInParticipationRolesValid(t *testing.T) {
	for _, role := range []ParticipationRole{RoleExhibition, RoleNonAdvancing} {
		if !ValidParticipationRole(role) {
			t.Errorf("built-in role %q not valid", role)
		}
	}
	if !ValidParticipationRole("") {
		t.Error("empty role must be valid (means no role assigned)")
	}
	if ValidParticipationRole("NoSuchRole") {
		t.Error("unregistered role reported valid")
	}
}

func TestRegisterParticipationRolePanics(t *testing.T) {
	mustPanic(t, "empty role", func() { RegisterParticipationRole("") })
	mustPanic(t, "duplicate role", func() { RegisterParticipationRole(RoleExhibition) })
}

func TestRegisterParticipationRoleAdds(t *testing.T) {
	const role ParticipationRole = "TestRegisteredParticipationRole"
	if ValidParticipationRole(role) {
		t.Fatalf("role %q unexpectedly already registered", role)
	}
	RegisterParticipationRole(role)
	if !ValidParticipationRole(role) {
		t.Errorf("role %q not valid after registration", role)
	}
}

func TestParticipationRolesSortedNoEmpty(t *testing.T) {
	roles := ParticipationRoles()
	if !slices.IsSorted(roles) {
		t.Errorf("ParticipationRoles not sorted: %v", roles)
	}
	if slices.Contains(roles, ParticipationRole("")) {
		t.Error("ParticipationRoles includes the empty role")
	}
	if slices.Contains(roles, ParticipationRole(StandardRoleToken)) {
		t.Error("ParticipationRoles includes the Standard display token")
	}
	for _, role := range []ParticipationRole{RoleExhibition, RoleNonAdvancing} {
		if !slices.Contains(roles, role) {
			t.Errorf("ParticipationRoles missing built-in %q: %v", role, roles)
		}
	}
}

func TestParseParticipationRole(t *testing.T) {
	cases := []struct {
		name string
		want ParticipationRole
		ok   bool
	}{
		{"", "", true},
		{"Standard", "", true},
		{"Exhibition", RoleExhibition, true},
		{"NonAdvancing", RoleNonAdvancing, true},
		{"Competing", "", false},
		{"exhibition", "", false},
		{" Exhibition ", "", false},
	}
	for _, tc := range cases {
		got, ok := ParseParticipationRole(tc.name)
		if ok != tc.ok {
			t.Errorf("ParseParticipationRole(%q) ok = %v, want %v", tc.name, ok, tc.ok)
		}
		if got != tc.want {
			t.Errorf("ParseParticipationRole(%q) = %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestNormalizeImportedRole(t *testing.T) {
	cases := []struct {
		name string
		want ParticipationRole
	}{
		{"", ""},
		{"Standard", ""},
		{"Exhibition", RoleExhibition},
		{"NonAdvancing", RoleNonAdvancing},
		// Unknown tokens survive an import verbatim: upstream
		// systems have their own vocabulary and roles are inert
		// tags, so keeping an unusual value beats dropping it.
		{"SomethingElse", ParticipationRole("SomethingElse")},
	}
	for _, tc := range cases {
		if got := normalizeImportedRole(tc.name); got != tc.want {
			t.Errorf("normalizeImportedRole(%q) = %q, want %q", tc.name, got, tc.want)
		}
	}
}
