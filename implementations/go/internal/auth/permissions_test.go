package auth

import "testing"

func TestRolePermissions(t *testing.T) {
	for _, tc := range []struct {
		role           Role
		passwordChange bool
	}{
		{Administrator, true},
		{Viewer, false},
	} {
		t.Run(string(tc.role), func(t *testing.T) {
			for _, permission := range []Permission{ReadSession, RevokeSession, ReadServer} {
				if !tc.role.Allows(permission) {
					t.Errorf("expected permission %s", permission)
				}
			}
			if tc.role.Allows(ChangeOwnPassword) != tc.passwordChange {
				t.Error("unexpected password change grant")
			}
			if tc.role.Allows(FinishSetup) != (tc.role == Administrator) {
				t.Error("unexpected setup completion grant")
			}
			if tc.role.Allows(Permission("future:write")) {
				t.Error("unknown permissions must be denied")
			}
		})
	}
	for _, permission := range []Permission{ReadSession, RevokeSession, ChangeOwnPassword, ReadServer, FinishSetup} {
		if Role("unknown").Allows(permission) {
			t.Errorf("unknown role was granted %s", permission)
		}
	}
}
