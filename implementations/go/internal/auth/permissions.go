package auth

import "slices"

type Role string
type Permission string

const (
	Administrator Role = "administrator"
	Viewer        Role = "viewer"

	ReadSession       Permission = "session:read"
	RevokeSession     Permission = "session:revoke"
	ChangeOwnPassword Permission = "password:change"
	ReadServer        Permission = "server:read"
	FinishSetup       Permission = "setup:complete"
)

type Principal struct {
	Username         string
	Role             Role
	SetupComplete    bool
	DiscoverySources []string
}

func (r Role) Permissions() []Permission {
	switch r {
	case Administrator:
		return []Permission{ReadSession, RevokeSession, ChangeOwnPassword, ReadServer, FinishSetup}
	case Viewer:
		return []Permission{ReadSession, RevokeSession, ReadServer}
	default:
		return nil
	}
}

func (r Role) Allows(permission Permission) bool {
	return slices.Contains(r.Permissions(), permission)
}
