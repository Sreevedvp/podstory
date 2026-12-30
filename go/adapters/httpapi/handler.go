// Package httpapi serves an engine over REST and one WebSocket per browser tab.
package httpapi

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/sreevedvp/podstory/go/core"
)

// ErrUnauthenticated is what an Authenticator returns when nobody is logged in.
var ErrUnauthenticated = errors.New("not signed in")

// Authenticator finds out who sent a request. For a stream it is asked again
// with the same request while the stream is open, so that a logout ends it.
type Authenticator interface {
	Authenticate(r *http.Request) (core.Principal, error)
}

// Options change the defaults of a Handler.
type Options struct {
	Logger *slog.Logger
	// AllowedOrigins are extra origins, such as https://app.example.com, that may
	// open a stream. The server's own origin always may.
	AllowedOrigins []string
	// MaxStreams limits the streams of one connection. The default is 20.
	MaxStreams int
	// SessionRecheck is how often an open connection confirms the login. The
	// default is 15 seconds.
	SessionRecheck time.Duration
}

// Handler serves the PodStory API. Mount it with http.StripPrefix to use a path.
type Handler struct {
	engine  *core.Engine
	auth    Authenticator
	options Options
	mux     *http.ServeMux
}

// New builds a handler. Every route asks the authenticator first.
func New(engine *core.Engine, auth Authenticator, options Options) *Handler {
	if engine == nil || auth == nil {
		panic("podstory: httpapi needs an engine and an authenticator")
	}
	if options.Logger == nil {
		options.Logger = slog.New(slog.DiscardHandler)
	}
	if options.MaxStreams <= 0 {
		options.MaxStreams = 20
	}
	if options.SessionRecheck <= 0 {
		options.SessionRecheck = 15 * time.Second
	}
	h := &Handler{engine: engine, auth: auth, options: options, mux: http.NewServeMux()}
	h.mux.HandleFunc("GET /namespaces", h.signedIn(h.namespaces))
	h.mux.HandleFunc("GET /namespaces/{ns}/pods", h.signedIn(h.pods))
	h.mux.HandleFunc("GET /namespaces/{ns}/pods/{pod}/story", h.signedIn(h.story))
	h.mux.HandleFunc("GET /presets", h.signedIn(h.presets))
	h.mux.HandleFunc("GET /namespaces/{ns}/presets/{id}", h.signedIn(h.runPreset))
	h.mux.HandleFunc("GET /stream", h.signedIn(h.stream))
	return h
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) { h.mux.ServeHTTP(w, r) }

type principalHandler func(w http.ResponseWriter, r *http.Request, principal core.Principal)

func (h *Handler) signedIn(next principalHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		principal, err := h.auth.Authenticate(r)
		if err != nil {
			WriteAuthError(w, h.options.Logger, err)
			return
		}
		next(w, r, principal)
	}
}

func (h *Handler) namespaces(w http.ResponseWriter, r *http.Request, principal core.Principal) {
	namespaces, err := h.engine.Namespaces(r.Context(), principal)
	h.answer(w, r, namespaces, err)
}

func (h *Handler) pods(w http.ResponseWriter, r *http.Request, principal core.Principal) {
	targets, err := h.engine.Targets(r.Context(), principal, r.PathValue("ns"))
	h.answer(w, r, targets, err)
}

func (h *Handler) story(w http.ResponseWriter, r *http.Request, principal core.Principal) {
	target := core.Target{Namespace: r.PathValue("ns"), Pod: r.PathValue("pod"), Container: r.URL.Query().Get("container")}
	story, err := h.engine.Story(r.Context(), principal, target)
	h.answer(w, r, story, err)
}

type presetJSON struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Action      string `json:"action"`
	NeedsPod    bool   `json:"needsPod"`
}

func (h *Handler) presets(w http.ResponseWriter, _ *http.Request, _ core.Principal) {
	list := []presetJSON{}
	for _, p := range h.engine.Presets() {
		list = append(list, presetJSON{p.ID, p.Name, p.Description, string(p.Action), p.Action.NeedsPod()})
	}
	WriteJSON(w, http.StatusOK, list)
}

func (h *Handler) runPreset(w http.ResponseWriter, r *http.Request, principal core.Principal) {
	query := r.URL.Query()
	target := core.Target{Namespace: r.PathValue("ns"), Pod: query.Get("pod"), Container: query.Get("container")}
	result, err := h.engine.RunPreset(r.Context(), principal, r.PathValue("id"), target)
	h.answer(w, r, result, err)
}

func (h *Handler) answer(w http.ResponseWriter, r *http.Request, value any, err error) {
	if err != nil {
		h.fail(w, r, err)
		return
	}
	WriteJSON(w, http.StatusOK, value)
}

func (h *Handler) fail(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, core.ErrForbidden):
		WriteError(w, http.StatusForbidden, "forbidden", "You do not have access to this namespace.")
	case errors.Is(err, core.ErrNotFound):
		WriteError(w, http.StatusNotFound, "not_found", "This pod does not exist any more.")
	case errors.Is(err, core.ErrInvalid):
		WriteError(w, http.StatusBadRequest, "bad_request", "The request is not valid.")
	default:
		if r.Context().Err() == nil {
			h.options.Logger.Error("request failed", "path", r.URL.Path, "error", err)
		}
		WriteError(w, http.StatusServiceUnavailable, "unavailable", "PodStory could not finish this. Try again in a moment.")
	}
}

// WriteJSON sends a value that browsers and proxies must not keep.
func WriteJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

// WriteError sends the error format that every route uses.
func WriteError(w http.ResponseWriter, status int, code, message string) {
	WriteJSON(w, status, map[string]any{"error": map[string]string{"code": code, "message": message}})
}

// WriteAuthError answers a request whose sender an Authenticator did not accept.
func WriteAuthError(w http.ResponseWriter, logger *slog.Logger, err error) {
	if errors.Is(err, ErrUnauthenticated) {
		WriteError(w, http.StatusUnauthorized, "unauthenticated", "Sign in first.")
		return
	}
	logger.Error("could not check the login", "error", err)
	WriteError(w, http.StatusServiceUnavailable, "unavailable", "Your login could not be checked. Try again in a moment.")
}
