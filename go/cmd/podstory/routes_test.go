package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/sreevedvp/podstory/go/adapters/oidc"
	"github.com/sreevedvp/podstory/go/adapters/postgres"
	"github.com/sreevedvp/podstory/go/adapters/postgres/postgrestest"
	"github.com/sreevedvp/podstory/go/core"
	"github.com/sreevedvp/podstory/go/core/coretest"
)

type site struct {
	*testing.T
	handler http.Handler
	store   *postgres.Store
	source  *coretest.Source
}

func newSite(t *testing.T) site {
	t.Helper()
	store, err := postgres.Open(t.Context(), postgrestest.URL(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(store.Close)
	config := config{PublicURL: "http://localhost:8080", WebDir: t.TempDir(), Namespaces: []string{"orders", "payments"}}
	login, err := oidc.New(oidc.Config{Issuer: "http://localhost:1", ClientID: "x", PublicURL: config.PublicURL, Store: store})
	if err != nil {
		t.Fatal(err)
	}
	source := &coretest.Source{}
	engine, err := core.New(core.Config{Source: source, Authorizer: store, Audit: store, Namespaces: config.Namespaces})
	if err != nil {
		t.Fatal(err)
	}
	return site{t, routes(config, slog.New(slog.DiscardHandler), engine, login, store), store, source}
}

// addUser signs someone in without a login provider. The session ID is the name.
func (s site) addUser(name string, admin bool) core.Principal {
	s.Helper()
	user, err := s.store.SaveUser(s.Context(), "test", name, name+"@example.com", admin)
	if err != nil {
		s.Fatal(err)
	}
	id := sha256.Sum256([]byte(name))
	if err := s.store.CreateSession(s.Context(), id[:], user.ID, time.Now().Add(time.Hour)); err != nil {
		s.Fatal(err)
	}
	return user
}

func (s site) send(user, method, path, body string) (int, string) {
	s.Helper()
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	if user != "" {
		request.Header.Set("Cookie", "podstory-session="+user)
	}
	if method != "GET" && user != "" {
		var me struct{ CSRFToken string }
		_, answer := s.send(user, "GET", "/api/me", "")
		_ = json.Unmarshal([]byte(answer), &me)
		request.Header.Set(oidc.CSRFHeader, me.CSRFToken)
	}
	recorder := httptest.NewRecorder()
	s.handler.ServeHTTP(recorder, request)
	answer, _ := io.ReadAll(recorder.Body)
	return recorder.Code, string(answer)
}

func (s site) give(by, to, namespace, role string, lasting time.Duration) int {
	s.Helper()
	body := map[string]any{"email": to + "@example.com", "namespace": namespace, "role": role}
	if lasting != 0 {
		body["expiresAt"] = time.Now().Add(lasting)
	}
	data, _ := json.Marshal(body)
	status, _ := s.send(by, "POST", "/api/grants", string(data))
	return status
}

func (s site) grantID(admin, email, namespace, role string) string {
	s.Helper()
	_, answer := s.send(admin, "GET", "/api/grants", "")
	var list []grantJSON
	if err := json.Unmarshal([]byte(answer), &list); err != nil {
		s.Fatal(err, answer)
	}
	for _, g := range list {
		if g.Email == email+"@example.com" && g.Namespace == namespace && string(g.Role) == role {
			return g.ID
		}
	}
	return ""
}

func TestEveryDataRouteNeedsASession(t *testing.T) {
	s := newSite(t)
	for _, route := range []string{
		"GET /api/me",
		"GET /api/namespaces",
		"GET /api/namespaces/payments/pods",
		"GET /api/namespaces/payments/pods/api/story",
		"GET /api/namespaces/payments/presets/unhealthy-pods",
		"GET /api/presets",
		"GET /api/stream",
		"GET /api/grants",
		"POST /api/grants",
		"DELETE /api/grants/1",
		"GET /api/audit",
		"GET /api/does-not-exist",
		"POST /auth/logout",
	} {
		method, path, _ := strings.Cut(route, " ")
		for _, session := range []string{"", "guess"} {
			if status, _ := s.send(session, method, path, ""); status != http.StatusUnauthorized {
				t.Errorf("%s with session %q: %d", route, session, status)
			}
		}
	}
}

// TestRoles goes through the table of roles and actions in the plan.
func TestRoles(t *testing.T) {
	s := newSite(t)
	for _, name := range []string{"nobody", "viewer", "owner", "stranger", "target"} {
		s.addUser(name, false)
	}
	s.addUser("admin", true)
	for _, grant := range [][3]string{{"viewer", "payments", "viewer"}, {"owner", "payments", "owner"}, {"stranger", "orders", "owner"}} {
		if status := s.give("admin", grant[0], grant[1], grant[2], 0); status != 201 {
			t.Fatalf("setup %v: %d", grant, status)
		}
	}
	actions := map[string]func(user string) int{
		"read logs": func(user string) int {
			status, _ := s.send(user, "GET", "/api/namespaces/payments/pods", "")
			return status
		},
		"give viewer": func(user string) int { return s.give(user, "target", "payments", "viewer", time.Hour) },
		"give owner":  func(user string) int { return s.give(user, "target", "payments", "owner", time.Hour) },
		"take viewer": func(user string) int {
			s.give("admin", "target", "payments", "viewer", time.Hour)
			status, _ := s.send(user, "DELETE", "/api/grants/"+s.grantID("admin", "target", "payments", "viewer"), "")
			return status
		},
		"take owner": func(user string) int {
			s.give("admin", "target", "payments", "owner", time.Hour)
			status, _ := s.send(user, "DELETE", "/api/grants/"+s.grantID("admin", "target", "payments", "owner"), "")
			return status
		},
		"read audit": func(user string) int {
			status, _ := s.send(user, "GET", "/api/audit?namespace=payments", "")
			return status
		},
	}
	for user, want := range map[string]map[string]int{
		"nobody":   {},
		"stranger": {},
		"viewer":   {"read logs": 200},
		"owner":    {"read logs": 200, "give viewer": 201, "take viewer": 204, "read audit": 200},
		"admin":    {"give viewer": 201, "give owner": 201, "take viewer": 204, "take owner": 204, "read audit": 200},
	} {
		for action, try := range actions {
			expected := want[action]
			if expected == 0 {
				expected = http.StatusForbidden
			}
			if got := try(user); got != expected {
				t.Errorf("%s, %s: got %d, want %d", user, action, got, expected)
			}
		}
	}
}

func TestGrants(t *testing.T) {
	s := newSite(t)
	for _, name := range []string{"owner", "alice", "later"} {
		s.addUser(name, false)
	}
	s.addUser("admin", true)
	if status := s.give("admin", "owner", "payments", "owner", 2*time.Hour); status != 201 {
		t.Fatal(status)
	}
	for name, test := range map[string]struct{ got, want int }{
		"longer than own":        {s.give("owner", "alice", "payments", "viewer", 3*time.Hour), 422},
		"endless":                {s.give("owner", "alice", "payments", "viewer", 0), 422},
		"already over":           {s.give("owner", "alice", "payments", "viewer", -time.Hour), 400},
		"unknown person":         {s.give("owner", "carol", "payments", "viewer", time.Hour), 422},
		"unknown role":           {s.give("admin", "alice", "payments", "root", time.Hour), 400},
		"unlisted namespace":     {s.give("admin", "alice", "kube-system", "viewer", time.Hour), 403},
		"address test by viewer": {s.give("alice", "carol", "payments", "viewer", time.Hour), 403},
		"allowed":                {s.give("owner", "alice", "payments", "viewer", time.Hour), 201},
	} {
		if test.got != test.want {
			t.Errorf("%s: got %d, want %d", name, test.got, test.want)
		}
	}
	later := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	muchLater := time.Now().Add(90 * time.Minute).UTC().Format(time.RFC3339)
	for name, test := range map[string]struct {
		times string
		want  int
	}{
		"later":                 {fmt.Sprintf(`"startsAt":%q,"expiresAt":%q`, later, muchLater), 201},
		"ends before it starts": {fmt.Sprintf(`"startsAt":%q,"expiresAt":%q`, muchLater, later), 400},
		"unknown time zone":     {fmt.Sprintf(`"expiresAt":%q,"daily":{"from":"09:00","to":"17:00","timeZone":"Nowhere"}`, later), 400},
		"hours the wrong way":   {fmt.Sprintf(`"expiresAt":%q,"daily":{"from":"17:00","to":"09:00","timeZone":"UTC"}`, later), 400},
	} {
		body := `{"email":"later@example.com","namespace":"payments","role":"viewer",` + test.times + `}`
		if status, answer := s.send("owner", "POST", "/api/grants", body); status != test.want {
			t.Errorf("%s: got %d %s", name, status, answer)
		}
	}
	if status, _ := s.send("later", "GET", "/api/namespaces/payments/pods", ""); status != 403 {
		t.Errorf("access before it starts: %d", status)
	}
	if _, body := s.send("later", "GET", "/api/grants", ""); !strings.Contains(body, `"active":false,"opensAt"`) {
		t.Errorf("future grant: %s", body)
	}
	ownerHours := fmt.Sprintf(`{"email":"alice@example.com","namespace":"payments","role":"owner","expiresAt":%q,"daily":{"from":"00:00","to":"24:00","timeZone":"UTC"}}`, later)
	if status, _ := s.send("admin", "POST", "/api/grants", ownerHours); status != 400 {
		t.Errorf("an owner with hours: %d", status)
	}

	misspelled := `{"email":"alice@example.com","namespace":"payments","role":"viewer","expires":"2026-12-31T00:00:00Z"}`
	if status, _ := s.send("admin", "POST", "/api/grants", misspelled); status != 400 {
		t.Errorf("a misspelled end was accepted: %d", status)
	}

	if status, body := s.send("alice", "GET", "/api/namespaces", ""); !strings.Contains(body, `"name":"payments","expiresAt"`) || strings.Contains(body, "orders") {
		t.Errorf("alice sees %d %s", status, body)
	}
	id := s.grantID("owner", "alice", "payments", "viewer")
	for range 2 {
		if status, _ := s.send("owner", "DELETE", "/api/grants/"+id, ""); status != 204 {
			t.Errorf("revoke: %d", status)
		}
	}
	if status, _ := s.send("alice", "GET", "/api/namespaces/payments/pods", ""); status != 403 {
		t.Errorf("after revoking: %d", status)
	}
	if status, _ := s.send("owner", "DELETE", "/api/grants/no-such-id", ""); status != 404 {
		t.Errorf("unknown grant: %d", status)
	}

	_, body := s.send("owner", "GET", "/api/audit", "")
	var events []auditJSON
	if err := json.Unmarshal([]byte(body), &events); err != nil {
		t.Fatal(err)
	}
	var actions []string
	for _, e := range events {
		actions = append(actions, fmt.Sprintf("%s %s %s", strings.TrimSuffix(e.Email, "@example.com"), e.Action, strings.TrimSuffix(e.Details["person"], "@example.com")))
	}
	if got := strings.Join(actions, ", "); got != "owner grant.revoke alice, owner grant.create later, owner grant.create alice, admin grant.create owner" {
		t.Errorf("audit: %s", got)
	}
	if status, _ := s.send("owner", "GET", "/api/audit?namespace=orders", ""); status != 403 {
		t.Errorf("audit of another namespace: %d", status)
	}
}

func TestChangesNeedTheToken(t *testing.T) {
	s := newSite(t)
	s.addUser("admin", true)
	request := httptest.NewRequest("POST", "/api/grants", strings.NewReader("{}"))
	request.Header.Set("Cookie", "podstory-session=admin")
	recorder := httptest.NewRecorder()
	s.handler.ServeHTTP(recorder, request)
	if recorder.Code != 403 || !strings.Contains(recorder.Body.String(), "csrf") {
		t.Errorf("got %d %s", recorder.Code, recorder.Body)
	}
}
