package core

import (
	"testing"
	"time"
)

func TestEveryRoleAndAction(t *testing.T) {
	now := time.Now()
	soon, later := now.Add(time.Hour), now.Add(2*time.Hour)
	const here, elsewhere = "payments", "orders"
	everything := []Action{ActionReadLogs, ActionGrantViewer, ActionGrantOwner, ActionReadAudit}

	for _, test := range []struct {
		name    string
		admin   bool
		grants  []Grant
		allowed map[Action]time.Time
	}{
		{name: "nobody"},
		{name: "viewer", grants: []Grant{{here, RoleViewer, soon}}, allowed: map[Action]time.Time{ActionReadLogs: soon}},
		{name: "owner", grants: []Grant{{here, RoleOwner, soon}},
			allowed: map[Action]time.Time{ActionReadLogs: soon, ActionGrantViewer: soon, ActionReadAudit: soon}},
		{name: "admin without a grant", admin: true,
			allowed: map[Action]time.Time{ActionGrantViewer: {}, ActionGrantOwner: {}, ActionReadAudit: {}}},
		{name: "admin with a grant", admin: true, grants: []Grant{{here, RoleViewer, soon}},
			allowed: map[Action]time.Time{ActionReadLogs: soon, ActionGrantViewer: {}, ActionGrantOwner: {}, ActionReadAudit: {}}},
		{name: "owner of another namespace", grants: []Grant{{elsewhere, RoleOwner, time.Time{}}}},
		{name: "expired owner", grants: []Grant{{here, RoleOwner, now}}},
		{name: "unknown role", grants: []Grant{{here, "root", soon}}},
		{name: "long viewer and short owner", grants: []Grant{{here, RoleViewer, later}, {here, RoleOwner, soon}},
			allowed: map[Action]time.Time{ActionReadLogs: later, ActionGrantViewer: soon, ActionReadAudit: soon}},
		{name: "endless and short", grants: []Grant{{here, RoleViewer, time.Time{}}, {here, RoleViewer, soon}},
			allowed: map[Action]time.Time{ActionReadLogs: {}}},
	} {
		for _, action := range everything {
			got := DecideByGrants(Principal{ID: "x", Admin: test.admin}, action, here, test.grants, now)
			until, want := test.allowed[action]
			if got.Allowed != want || !got.ExpiresAt.Equal(until) {
				t.Errorf("%s, %s: got %+v, want %v until %v", test.name, action, got, want, until)
			}
		}
		if got := DecideByGrants(Principal{ID: "x", Admin: test.admin}, "unknown", here, test.grants, now); got.Allowed {
			t.Errorf("%s may do something unknown", test.name)
		}
	}
}
