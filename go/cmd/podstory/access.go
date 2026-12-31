package main

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/sreevedvp/podstory/go/adapters/httpapi"
	"github.com/sreevedvp/podstory/go/adapters/postgres"
	"github.com/sreevedvp/podstory/go/core"
)

const auditPage = 100

// accessAPI serves the current user, grants and the audit list.
type accessAPI struct {
	auth       httpapi.Authenticator
	csrfToken  func(*http.Request) string
	store      *postgres.Store
	namespaces []string
	logger     *slog.Logger
}

func (a accessAPI) register(mux *http.ServeMux) {
	mux.HandleFunc("GET /me", a.signedIn(a.me))
	mux.HandleFunc("GET /grants", a.signedIn(a.listGrants))
	mux.HandleFunc("POST /grants", a.signedIn(a.createGrant))
	mux.HandleFunc("DELETE /grants/{id}", a.signedIn(a.revokeGrant))
	mux.HandleFunc("GET /audit", a.signedIn(a.listAudit))
}

func (a accessAPI) signedIn(next func(http.ResponseWriter, *http.Request, core.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		principal, err := a.auth.Authenticate(r)
		if err != nil {
			httpapi.WriteAuthError(w, a.logger, err)
			return
		}
		next(w, r, principal)
	}
}

func (a accessAPI) me(w http.ResponseWriter, r *http.Request, principal core.Principal) {
	managed, err := a.store.Managed(r.Context(), principal, a.namespaces)
	if err != nil {
		a.fail(w, err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, map[string]any{
		"id":        principal.ID,
		"email":     principal.Email,
		"admin":     principal.Admin,
		"manages":   managed,
		"csrfToken": a.csrfToken(r),
	})
}

type grantJSON struct {
	ID        string     `json:"id"`
	Email     string     `json:"email"`
	Namespace string     `json:"namespace"`
	Role      core.Role  `json:"role"`
	GrantedBy string     `json:"grantedBy"`
	CreatedAt time.Time  `json:"createdAt"`
	StartsAt  time.Time  `json:"startsAt"`
	ExpiresAt time.Time  `json:"expiresAt,omitzero"`
	Daily     *hoursJSON `json:"daily,omitempty"`
	// Active is false outside the time range. ActiveUntil is the end of the current
	// range, and OpensAt the start of the next one.
	Active      bool      `json:"active"`
	ActiveUntil time.Time `json:"activeUntil,omitzero"`
	OpensAt     time.Time `json:"opensAt,omitzero"`
	Manageable  bool      `json:"manageable"`
}

// hoursJSON limits access to some hours of each day, such as 09:00 to 17:00.
type hoursJSON struct {
	From string `json:"from"`
	To   string `json:"to"`
	// TimeZone is an IANA name, such as Asia/Kolkata.
	TimeZone string `json:"timeZone"`
}

func (a accessAPI) listGrants(w http.ResponseWriter, r *http.Request, principal core.Principal) {
	grants, err := a.store.ListGrants(r.Context(), principal)
	if err != nil {
		a.fail(w, err)
		return
	}
	list := make([]grantJSON, len(grants))
	for i, g := range grants {
		list[i] = grantJSON{
			ID: g.ID, Email: g.Email, Namespace: g.Namespace, Role: g.Role, GrantedBy: g.GrantedBy, CreatedAt: g.CreatedAt,
			StartsAt: g.StartsAt, ExpiresAt: g.ExpiresAt, Active: g.Active, ActiveUntil: g.ActiveUntil, OpensAt: g.OpensAt, Manageable: g.Manageable,
		}
		if g.Daily != nil {
			list[i].Daily = &hoursJSON{g.Daily.FromText(), g.Daily.ToText(), g.Daily.TimeZone}
		}
	}
	httpapi.WriteJSON(w, http.StatusOK, list)
}

func (a accessAPI) createGrant(w http.ResponseWriter, r *http.Request, principal core.Principal) {
	var request struct {
		Email     string    `json:"email"`
		Namespace string    `json:"namespace"`
		Role      core.Role `json:"role"`
		// StartsAt is absent or null for access that begins at once.
		StartsAt *time.Time `json:"startsAt"`
		// ExpiresAt is absent or null for access without an end.
		ExpiresAt *time.Time `json:"expiresAt"`
		Daily     *hoursJSON `json:"daily"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10))
	// A misspelled expiresAt must not turn into access without an end.
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil || !request.Role.Valid() || request.Email == "" {
		httpapi.WriteError(w, http.StatusBadRequest, "bad_request", "The request is not valid.")
		return
	}
	if !slices.Contains(a.namespaces, request.Namespace) {
		a.fail(w, core.ErrForbidden)
		return
	}
	grant := postgres.NewGrant{Email: request.Email, Grant: core.Grant{Namespace: request.Namespace, Role: request.Role}}
	if request.ExpiresAt != nil {
		grant.ExpiresAt = *request.ExpiresAt
	}
	if request.StartsAt != nil {
		grant.StartsAt = *request.StartsAt
	}
	if request.Daily != nil {
		hours, err := core.ParseDailyHours(request.Daily.From, request.Daily.To, request.Daily.TimeZone)
		if err != nil {
			a.fail(w, err)
			return
		}
		grant.Daily = &hours
	}
	if err := a.store.CreateGrant(r.Context(), principal, grant); err != nil {
		a.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusCreated)
}

func (a accessAPI) revokeGrant(w http.ResponseWriter, r *http.Request, principal core.Principal) {
	if err := a.store.RevokeGrant(r.Context(), principal, r.PathValue("id")); err != nil {
		a.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type auditJSON struct {
	ID        int64             `json:"id"`
	Email     string            `json:"email"`
	Action    string            `json:"action"`
	Namespace string            `json:"namespace"`
	Pod       string            `json:"pod,omitempty"`
	At        time.Time         `json:"at"`
	Details   map[string]string `json:"details"`
}

// listAudit answers one page. The last ID is the "before" of the next page.
func (a accessAPI) listAudit(w http.ResponseWriter, r *http.Request, principal core.Principal) {
	query := r.URL.Query()
	filter := postgres.AuditFilter{Namespace: query.Get("namespace"), Limit: auditPage}
	if before := query.Get("before"); before != "" {
		id, err := strconv.ParseInt(before, 10, 64)
		if err != nil || id < 1 {
			httpapi.WriteError(w, http.StatusBadRequest, "bad_request", "The request is not valid.")
			return
		}
		filter.Before = id
	}
	entries, err := a.store.ListAudit(r.Context(), principal, filter)
	if err != nil {
		a.fail(w, err)
		return
	}
	list := make([]auditJSON, len(entries))
	for i, e := range entries {
		list[i] = auditJSON{e.ID, e.Email, e.Action, e.Namespace, e.Pod, e.At, e.Details}
	}
	httpapi.WriteJSON(w, http.StatusOK, list)
}

func (a accessAPI) fail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, core.ErrForbidden):
		httpapi.WriteError(w, http.StatusForbidden, "forbidden", "You may not do this in this namespace.")
	case errors.Is(err, core.ErrNotFound):
		httpapi.WriteError(w, http.StatusNotFound, "not_found", "This access does not exist any more.")
	case errors.Is(err, postgres.ErrUnknownPerson):
		httpapi.WriteError(w, http.StatusUnprocessableEntity, "unknown_person", "Nobody with this address has signed in to PodStory yet. Ask them to sign in once, then try again.")
	case errors.Is(err, postgres.ErrTooLong):
		httpapi.WriteError(w, http.StatusUnprocessableEntity, "too_long", "You cannot give access that lasts longer than your own.")
	case errors.Is(err, core.ErrInvalid):
		httpapi.WriteError(w, http.StatusBadRequest, "bad_request", "These times do not work. The end must be in the future and after the start.")
	default:
		a.logger.Error("access request failed", "error", err)
		httpapi.WriteError(w, http.StatusServiceUnavailable, "unavailable", "PodStory could not finish this. Try again in a moment.")
	}
}
