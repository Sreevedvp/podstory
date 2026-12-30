package core

import "time"

// Role is what a grant makes someone in a namespace.
type Role string

const (
	RoleViewer Role = "viewer"
	RoleOwner  Role = "owner"
)

// Valid reports whether the role exists.
func (r Role) Valid() bool { return r == RoleViewer || r == RoleOwner }

// ManageAction is what someone needs to be allowed to give or remove the role.
func (r Role) ManageAction() Action {
	if r == RoleOwner {
		return ActionGrantOwner
	}
	return ActionGrantViewer
}

// Grant gives one principal a role in one namespace.
type Grant struct {
	Namespace string
	Role      Role
	// ExpiresAt is when the grant ends. Zero means that it does not.
	ExpiresAt time.Time
}

// DecideByGrants is the access policy of PodStory. It takes the principal's own
// grants that have not been revoked, and ignores expired ones and those of other
// namespaces.
//
//	Action               Viewer  Owner  Admin
//	read logs            yes     yes    needs a grant
//	manage viewers       no      yes    any namespace
//	manage owners        no      no     any namespace
//	read the audit list  no      yes    any namespace
func DecideByGrants(principal Principal, action Action, namespace string, grants []Grant, now time.Time) Decision {
	if principal.Admin && action != ActionReadLogs {
		switch action {
		case ActionGrantViewer, ActionGrantOwner, ActionReadAudit:
			return Decision{Allowed: true}
		}
		return Decision{}
	}
	var best Decision
	for _, grant := range grants {
		if namespace == "" || grant.Namespace != namespace || !grant.allows(action) {
			continue
		}
		decision := Decision{Allowed: true, ExpiresAt: grant.ExpiresAt}
		if expired(decision, now) {
			continue
		}
		// With several grants, the one that lasts longest counts.
		if !best.Allowed || !best.ExpiresAt.IsZero() && (decision.ExpiresAt.IsZero() || decision.ExpiresAt.After(best.ExpiresAt)) {
			best = decision
		}
	}
	return best
}

func (g Grant) allows(action Action) bool {
	switch action {
	case ActionReadLogs:
		return g.Role.Valid()
	case ActionGrantViewer, ActionReadAudit:
		return g.Role == RoleOwner
	default:
		return false
	}
}
