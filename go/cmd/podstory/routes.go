package main

import (
	"log/slog"
	"net/http"

	"github.com/sreevedvp/podstory/go/adapters/httpapi"
	"github.com/sreevedvp/podstory/go/adapters/oidc"
	"github.com/sreevedvp/podstory/go/adapters/postgres"
	"github.com/sreevedvp/podstory/go/core"
)

// routes puts the whole server together. Everything under /api needs a session,
// including paths that do not exist.
func routes(config config, logger *slog.Logger, engine *core.Engine, login *oidc.Login, store *postgres.Store) http.Handler {
	api := http.NewServeMux()
	accessAPI{auth: login, csrfToken: login.CSRFToken, store: store, namespaces: config.Namespaces, logger: logger}.register(api)
	api.Handle("/", httpapi.New(engine, login, httpapi.Options{
		Logger:         logger,
		AllowedOrigins: []string{config.PublicURL},
	}))

	mux := http.NewServeMux()
	mux.Handle("/api/", login.Require(http.StripPrefix("/api", api)))
	mux.Handle("/auth/", login.Handler())
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	if config.WebDir != "" {
		mux.Handle("/", webApp(config.WebDir))
	}
	return securityHeaders(mux)
}
