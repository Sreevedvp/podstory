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
		{name: "viewer", grants: []Grant{{Namespace: here, Role: RoleViewer, ExpiresAt: soon}}, allowed: map[Action]time.Time{ActionReadLogs: soon}},
		{name: "owner", grants: []Grant{{Namespace: here, Role: RoleOwner, ExpiresAt: soon}},
			allowed: map[Action]time.Time{ActionReadLogs: soon, ActionGrantViewer: soon, ActionReadAudit: soon}},
		{name: "admin without a grant", admin: true,
			allowed: map[Action]time.Time{ActionGrantViewer: {}, ActionGrantOwner: {}, ActionReadAudit: {}}},
		{name: "admin with a grant", admin: true, grants: []Grant{{Namespace: here, Role: RoleViewer, ExpiresAt: soon}},
			allowed: map[Action]time.Time{ActionReadLogs: soon, ActionGrantViewer: {}, ActionGrantOwner: {}, ActionReadAudit: {}}},
		{name: "owner of another namespace", grants: []Grant{{Namespace: elsewhere, Role: RoleOwner, ExpiresAt: time.Time{}}}},
		{name: "expired owner", grants: []Grant{{Namespace: here, Role: RoleOwner, ExpiresAt: now}}},
		{name: "unknown role", grants: []Grant{{Namespace: here, Role: "root", ExpiresAt: soon}}},
		{name: "long viewer and short owner", grants: []Grant{{Namespace: here, Role: RoleViewer, ExpiresAt: later}, {Namespace: here, Role: RoleOwner, ExpiresAt: soon}},
			allowed: map[Action]time.Time{ActionReadLogs: later, ActionGrantViewer: soon, ActionReadAudit: soon}},
		{name: "endless and short", grants: []Grant{{Namespace: here, Role: RoleViewer, ExpiresAt: time.Time{}}, {Namespace: here, Role: RoleViewer, ExpiresAt: soon}},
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

func TestTimeRanges(t *testing.T) {
	zone := "Asia/Kolkata"
	india, err := time.LoadLocation(zone)
	if err != nil {
		t.Fatal(err)
	}
	at := func(day, hour, minute int) time.Time { return time.Date(2026, 12, day, hour, minute, 0, 0, india) }
	once := Grant{StartsAt: at(28, 9, 0), ExpiresAt: at(28, 17, 0)}
	office := Grant{StartsAt: at(28, 9, 0), ExpiresAt: at(30, 17, 0), Daily: &DailyHours{From: 9 * 60, To: 17 * 60, TimeZone: zone}}
	early := Grant{StartsAt: at(28, 0, 0), ExpiresAt: at(28, 12, 0), Daily: office.Daily}
	unknown := Grant{Daily: &DailyHours{From: 0, To: 60, TimeZone: "Nowhere/Land"}}

	for name, test := range map[string]struct {
		grant       Grant
		now         time.Time
		until, next time.Time
	}{
		"once, before":           {grant: once, now: at(28, 8, 59), next: at(28, 9, 0)},
		"once, first moment":     {grant: once, now: at(28, 9, 0), until: at(28, 17, 0)},
		"once, last moment":      {grant: once, now: at(28, 17, 0)},
		"daily, days before":     {grant: office, now: at(20, 12, 0), next: at(28, 9, 0)},
		"daily, first day":       {grant: office, now: at(28, 12, 0), until: at(28, 17, 0)},
		"daily, evening":         {grant: office, now: at(28, 17, 0), next: at(29, 9, 0)},
		"daily, early next day":  {grant: office, now: at(29, 3, 0), next: at(29, 9, 0)},
		"daily, last day":        {grant: office, now: at(30, 16, 59), until: at(30, 17, 0)},
		"daily, after all":       {grant: office, now: at(30, 18, 0)},
		"daily, in another zone": {grant: office, now: at(29, 10, 0).UTC(), until: at(29, 17, 0)},
		"ends during the day":    {grant: early, now: at(28, 10, 0), until: at(28, 12, 0)},
		"unknown time zone":      {grant: unknown, now: at(28, 10, 0)},
	} {
		until, active := test.grant.ActiveUntil(test.now)
		if active != !test.until.IsZero() || !until.Equal(test.until) {
			t.Errorf("%s: active %v until %v, want %v", name, active, until, test.until)
		}
		if next := test.grant.NextOpening(test.now); !next.Equal(test.next) {
			t.Errorf("%s: opens at %v, want %v", name, next, test.next)
		}
	}
}

func TestDailyHoursFollowTheClockOfTheirZone(t *testing.T) {
	// Clocks in Berlin go forward on 28 March 2027, so 9:00 comes one hour sooner.
	grant := Grant{Daily: &DailyHours{From: 9 * 60, To: 17 * 60, TimeZone: "Europe/Berlin"}}
	for day, want := range map[int]int{27: 8, 28: 7} {
		opens := grant.NextOpening(time.Date(2027, 3, day, 1, 0, 0, 0, time.UTC))
		if opens.UTC().Hour() != want {
			t.Errorf("day %d opens at %v", day, opens.UTC())
		}
	}
}

func TestDailyHoursAreChecked(t *testing.T) {
	for text, want := range map[[3]string]bool{
		{"09:00", "17:00", "Asia/Kolkata"}: true,
		{"00:00", "24:00", "UTC"}:          true,
		{"17:00", "09:00", "UTC"}:          false,
		{"09:00", "09:00", "UTC"}:          false,
		{"9", "17:00", "UTC"}:              false,
		{"09:60", "17:00", "UTC"}:          false,
		{"09:00", "24:01", "UTC"}:          false,
		{"09:00", "17:00", ""}:             false,
		{"09:00", "17:00", "Local"}:        false,
		{"09:00", "17:00", "../etc"}:       false,
	} {
		hours, err := ParseDailyHours(text[0], text[1], text[2])
		if (err == nil) != want {
			t.Errorf("%v: %v", text, err)
		}
		if err == nil && (hours.FromText() != text[0] || hours.ToText() != text[1]) {
			t.Errorf("%v came back as %s to %s", text, hours.FromText(), hours.ToText())
		}
	}
}
