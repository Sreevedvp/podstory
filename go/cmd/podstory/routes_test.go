package main

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sreevedvp/podstory/go/adapters/oidc"
	"github.com/sreevedvp/podstory/go/adapters/postgres"
	"github.com/sreevedvp/podstory/go/adapters/postgres/postgrestest"
	"github.com/sreevedvp/podstory/go/core"
	"github.com/sreevedvp/podstory/go/core/coretest"
)

func TestEveryDataRouteNeedsASession(t *testing.T) {
	store, err := postgres.Open(t.Context(), postgrestest.URL(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(store.Close)
	config := config{PublicURL: "http://localhost:8080", WebDir: t.TempDir()}
	login, err := oidc.New(oidc.Config{Issuer: "http://localhost:1", ClientID: "x", PublicURL: config.PublicURL, Store: store})
	if err != nil {
		t.Fatal(err)
	}
	// Access is open here, so only the session check can produce a 401.
	engine, err := core.New(core.Config{Source: &coretest.Source{}, Authorizer: everyoneSignedIn{}, Audit: &coretest.Audit{}, Namespaces: []string{"payments"}})
	if err != nil {
		t.Fatal(err)
	}
	handler := routes(config, slog.New(slog.DiscardHandler), engine, login)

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
		for name, cookie := range map[string]string{"no cookie": "", "unknown session": "podstory-session=guess"} {
			method, path, _ := strings.Cut(route, " ")
			request := httptest.NewRequest(method, path, nil)
			if cookie != "" {
				request.Header.Set("Cookie", cookie)
			}
			recorder := httptest.NewRecorder()
			handler.ServeHTTP(recorder, request)
			if recorder.Code != http.StatusUnauthorized {
				t.Errorf("%s with %s: %d", route, name, recorder.Code)
			}
		}
	}
}
