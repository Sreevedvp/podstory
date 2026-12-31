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
	// StartsAt is when the grant begins. Zero means at once.
	StartsAt time.Time
	// ExpiresAt is when the grant ends. Zero means that it does not.
	ExpiresAt time.Time
	// Daily limits the grant to some hours of each day. Nil means the whole day.
	Daily *DailyHours
}

// ActiveUntil reports whether the grant gives access at this moment, and until
// when. The time is zero if nothing ends it.
func (g Grant) ActiveUntil(now time.Time) (until time.Time, active bool) {
	if now.Before(g.StartsAt) || !g.ExpiresAt.IsZero() && !now.Before(g.ExpiresAt) {
		return time.Time{}, false
	}
	if g.Daily == nil {
		return g.ExpiresAt, true
	}
	opens, closes, err := g.Daily.on(now, 0)
	if err != nil || now.Before(opens) || !now.Before(closes) {
		return time.Time{}, false
	}
	if !g.ExpiresAt.IsZero() && g.ExpiresAt.Before(closes) {
		closes = g.ExpiresAt
	}
	return closes, true
}

// NextOpening returns when a grant that is not active now becomes active. It is
// zero if the grant is active already or never will be again.
func (g Grant) NextOpening(now time.Time) time.Time {
	if _, active := g.ActiveUntil(now); active {
		return time.Time{}
	}
	from := now
	if g.StartsAt.After(from) {
		from = g.StartsAt
	}
	// The next opening is on that day or the day after.
	for day := range 2 {
		opening := from
		if g.Daily != nil {
			opens, _, err := g.Daily.on(from, day)
			if err != nil {
				return time.Time{}
			}
			if opens.After(from) {
				opening = opens
			}
		}
		if _, active := g.ActiveUntil(opening); active {
			return opening
		}
	}
	return time.Time{}
}

// DecideByGrants is the access policy of PodStory. It takes the principal's own
// grants that have not been revoked, and ignores those of other namespaces and those
// that are not active at this moment.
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
		until, active := grant.ActiveUntil(now)
		if !active {
			continue
		}
		decision := Decision{Allowed: true, ExpiresAt: until}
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
