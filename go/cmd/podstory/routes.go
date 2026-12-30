package main

import (
	"log/slog"
	"net/http"

	"github.com/sreevedvp/podstory/go/adapters/httpapi"
	"github.com/sreevedvp/podstory/go/adapters/oidc"
	"github.com/sreevedvp/podstory/go/core"
)

// routes puts the whole server together. Everything under /api needs a session,
// including paths that do not exist.
func routes(config config, logger *slog.Logger, engine *core.Engine, login *oidc.Login) http.Handler {
	api := http.NewServeMux()
	api.HandleFunc("GET /me", me(login, logger))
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

func me(login *oidc.Login, logger *slog.Logger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		principal, err := login.Authenticate(r)
		if err != nil {
			httpapi.WriteAuthError(w, logger, err)
			return
		}
		httpapi.WriteJSON(w, http.StatusOK, map[string]any{
			"id":        principal.ID,
			"email":     principal.Email,
			"admin":     principal.Admin,
			"csrfToken": login.CSRFToken(r),
		})
	}
}
