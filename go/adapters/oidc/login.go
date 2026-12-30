// Package oidc signs people in with an OpenID Connect provider and keeps their
// sessions on the server.
package oidc

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"

	"github.com/sreevedvp/podstory/go/adapters/httpapi"
	"github.com/sreevedvp/podstory/go/core"
)

const (
	defaultLifetime = 12 * time.Hour
	attemptLifetime = 10 * time.Minute
	providerTimeout = 10 * time.Second
	// CSRFHeader carries the token of the session on requests that change data.
	CSRFHeader = "X-CSRF-Token"
)

// Store keeps users and sessions.
type Store interface {
	SaveUser(ctx context.Context, issuer, subject, email string, admin bool) (core.Principal, error)
	CreateSession(ctx context.Context, idHash []byte, userID string, expiresAt time.Time) error
	FindSession(ctx context.Context, idHash []byte) (principal core.Principal, found bool, err error)
	DeleteSession(ctx context.Context, idHash []byte) error
}

// Config describes the provider and this server.
type Config struct {
	Issuer       string
	ClientID     string
	ClientSecret string
	// PublicURL is the address in the browser, such as https://logs.example.com.
	// Plain http is accepted for localhost only.
	PublicURL string
	// AdminSubjects are the provider's IDs of the admins.
	AdminSubjects []string
	// SessionLifetime is how long a login lasts. The default is 12 hours.
	SessionLifetime time.Duration
	// SignInPage is where a failed login goes, with ?error= and a code.
	SignInPage string
	Store      Store
	Logger     *slog.Logger
}

// Login serves /auth/login, /auth/callback and /auth/logout, and tells who sent
// a request.
type Login struct {
	config Config
	secure bool
	client *http.Client

	mu       sync.Mutex
	provider *oidc.Provider
}

var _ httpapi.Authenticator = (*Login)(nil)

func New(config Config) (*Login, error) {
	public, err := url.Parse(config.PublicURL)
	switch {
	case config.Issuer == "" || config.ClientID == "" || config.Store == nil:
		return nil, errors.New("login needs an issuer, a client ID and a store")
	case err != nil || public.Host == "" || strings.Trim(public.Path, "/") != "":
		return nil, errors.New("the public URL must be an address without a path")
	case public.Scheme != "https" && !(public.Scheme == "http" && loopback(public.Hostname())):
		return nil, errors.New("the public URL must use https, except on localhost")
	}
	config.PublicURL = public.Scheme + "://" + public.Host
	if config.SessionLifetime <= 0 {
		config.SessionLifetime = defaultLifetime
	}
	if config.SignInPage == "" {
		config.SignInPage = "/sign-in"
	}
	if config.Logger == nil {
		config.Logger = slog.New(slog.DiscardHandler)
	}
	return &Login{
		config: config,
		secure: public.Scheme == "https",
		client: &http.Client{Timeout: providerTimeout},
	}, nil
}

func loopback(host string) bool {
	ip := net.ParseIP(host)
	return host == "localhost" || ip != nil && ip.IsLoopback()
}

// Handler serves the login routes.
func (l *Login) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /auth/login", l.start)
	mux.HandleFunc("GET /auth/callback", l.callback)
	mux.Handle("POST /auth/logout", l.Require(http.HandlerFunc(l.logout)))
	return mux
}

// attempt is one login in progress. It lives in a short cookie, which ties the
// answer of the provider to the browser that asked.
type attempt struct {
	State    string `json:"s"`
	Nonce    string `json:"n"`
	Verifier string `json:"v"`
	Return   string `json:"r"`
}

func (l *Login) start(w http.ResponseWriter, r *http.Request) {
	oauth, _, err := l.oauth()
	if err != nil {
		l.failed(w, r, "provider_unavailable", err)
		return
	}
	try := attempt{
		State:    rand.Text(),
		Nonce:    rand.Text(),
		Verifier: oauth2.GenerateVerifier(),
		Return:   localPath(r.URL.Query().Get("return")),
	}
	data, err := json.Marshal(try)
	if err != nil {
		l.failed(w, r, "failed", err)
		return
	}
	l.setCookie(w, "login", base64.RawURLEncoding.EncodeToString(data), attemptLifetime)
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, oauth.AuthCodeURL(try.State, oidc.Nonce(try.Nonce), oauth2.S256ChallengeOption(try.Verifier)), http.StatusFound)
}

func (l *Login) callback(w http.ResponseWriter, r *http.Request) {
	try, ok := l.readAttempt(r)
	l.setCookie(w, "login", "", -1)
	query := r.URL.Query()
	if !ok || subtle.ConstantTimeCompare([]byte(query.Get("state")), []byte(try.State)) != 1 {
		l.failed(w, r, "expired", errors.New("the state does not match a login of this browser"))
		return
	}
	if code := query.Get("error"); code != "" {
		l.failed(w, r, "refused", fmt.Errorf("the provider answered %q", code))
		return
	}
	principal, err := l.identify(r.Context(), query.Get("code"), try)
	if err != nil {
		l.failed(w, r, "failed", err)
		return
	}
	// A login always gets a new session ID, and the old one stops working.
	if old, found := l.sessionID(r); found {
		if err := l.config.Store.DeleteSession(r.Context(), hash(old)); err != nil {
			l.failed(w, r, "failed", err)
			return
		}
	}
	id := rand.Text() + rand.Text()
	if err := l.config.Store.CreateSession(r.Context(), hash(id), principal.ID, time.Now().Add(l.config.SessionLifetime)); err != nil {
		l.failed(w, r, "failed", err)
		return
	}
	l.setCookie(w, "session", id, l.config.SessionLifetime)
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, try.Return, http.StatusSeeOther)
}

// identify exchanges the code and checks the ID token. The provider's tokens are
// dropped afterwards, because nothing else needs them.
func (l *Login) identify(ctx context.Context, code string, try attempt) (core.Principal, error) {
	oauth, verifier, err := l.oauth()
	if err != nil {
		return core.Principal{}, err
	}
	ctx = oidc.ClientContext(ctx, l.client)
	token, err := oauth.Exchange(ctx, code, oauth2.VerifierOption(try.Verifier))
	if err != nil {
		return core.Principal{}, fmt.Errorf("exchange code: %w", err)
	}
	raw, ok := token.Extra("id_token").(string)
	if !ok {
		return core.Principal{}, errors.New("the provider sent no ID token")
	}
	id, err := verifier.Verify(ctx, raw)
	if err != nil {
		return core.Principal{}, fmt.Errorf("check ID token: %w", err)
	}
	if subtle.ConstantTimeCompare([]byte(id.Nonce), []byte(try.Nonce)) != 1 {
		return core.Principal{}, errors.New("the ID token belongs to another login")
	}
	var claims struct {
		Email         string `json:"email"`
		EmailVerified bool   `json:"email_verified"`
	}
	if err := id.Claims(&claims); err != nil {
		return core.Principal{}, err
	}
	if !claims.EmailVerified {
		// People choose whom to give access by email, so an address that anyone
		// could have typed in must not be shown.
		claims.Email = ""
	}
	admin := slices.Contains(l.config.AdminSubjects, id.Subject)
	return l.config.Store.SaveUser(ctx, id.Issuer, id.Subject, claims.Email, admin)
}

func (l *Login) logout(w http.ResponseWriter, r *http.Request) {
	if id, found := l.sessionID(r); found {
		if err := l.config.Store.DeleteSession(r.Context(), hash(id)); err != nil {
			l.config.Logger.Error("could not end a session", "error", err)
			httpapi.WriteError(w, http.StatusServiceUnavailable, "unavailable", "You could not be signed out. Try again in a moment.")
			return
		}
	}
	l.setCookie(w, "session", "", -1)
	w.WriteHeader(http.StatusNoContent)
}

// Authenticate finds the user of a request.
func (l *Login) Authenticate(r *http.Request) (core.Principal, error) {
	id, found := l.sessionID(r)
	if !found {
		return core.Principal{}, httpapi.ErrUnauthenticated
	}
	principal, found, err := l.config.Store.FindSession(r.Context(), hash(id))
	if err != nil {
		return core.Principal{}, fmt.Errorf("find session: %w", err)
	}
	if !found {
		return core.Principal{}, httpapi.ErrUnauthenticated
	}
	return principal, nil
}

// CSRFToken returns the token that this session's page has to send with changes.
// Another site can make the browser send the cookie, but cannot read this.
func (l *Login) CSRFToken(r *http.Request) string {
	id, found := l.sessionID(r)
	if !found {
		return ""
	}
	mac := hmac.New(sha256.New, []byte(id))
	mac.Write([]byte("podstory csrf"))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// Require lets a request pass only with a session, and a request that changes
// data only with the token of that session as well.
func (l *Login) Require(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := l.Authenticate(r); err != nil {
			httpapi.WriteAuthError(w, l.config.Logger, err)
			return
		}
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
		default:
			if !hmac.Equal([]byte(r.Header.Get(CSRFHeader)), []byte(l.CSRFToken(r))) {
				httpapi.WriteError(w, http.StatusForbidden, "csrf", "Reload the page and try again.")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// oauth asks the provider for its settings on first use, so that PodStory can
// start, and serve existing sessions, while the provider is down.
func (l *Login) oauth() (*oauth2.Config, *oidc.IDTokenVerifier, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.provider == nil {
		// The provider keeps this context to load its keys later.
		provider, err := oidc.NewProvider(oidc.ClientContext(context.Background(), l.client), l.config.Issuer)
		if err != nil {
			return nil, nil, err
		}
		l.provider = provider
	}
	return &oauth2.Config{
		ClientID:     l.config.ClientID,
		ClientSecret: l.config.ClientSecret,
		Endpoint:     l.provider.Endpoint(),
		RedirectURL:  l.config.PublicURL + "/auth/callback",
		Scopes:       []string{oidc.ScopeOpenID, "email"},
	}, l.provider.Verifier(&oidc.Config{ClientID: l.config.ClientID}), nil
}

func (l *Login) failed(w http.ResponseWriter, r *http.Request, code string, err error) {
	l.config.Logger.Warn("a login failed", "code", code, "error", err)
	http.Redirect(w, r, l.config.SignInPage+"?error="+url.QueryEscape(code), http.StatusSeeOther)
}

func (l *Login) readAttempt(r *http.Request) (attempt, bool) {
	cookie, err := r.Cookie(l.cookieName("login"))
	if err != nil {
		return attempt{}, false
	}
	data, err := base64.RawURLEncoding.DecodeString(cookie.Value)
	if err != nil {
		return attempt{}, false
	}
	var try attempt
	if json.Unmarshal(data, &try) != nil || try.State == "" || try.Nonce == "" || try.Verifier == "" {
		return attempt{}, false
	}
	try.Return = localPath(try.Return)
	return try, true
}

func (l *Login) sessionID(r *http.Request) (string, bool) {
	cookie, err := r.Cookie(l.cookieName("session"))
	if err != nil || cookie.Value == "" {
		return "", false
	}
	return cookie.Value, true
}

// cookieName uses the __Host- prefix, with which browsers refuse a cookie that a
// neighboring subdomain set. It needs https.
func (l *Login) cookieName(name string) string {
	if l.secure {
		return "__Host-podstory-" + name
	}
	return "podstory-" + name
}

func (l *Login) setCookie(w http.ResponseWriter, name, value string, lifetime time.Duration) {
	http.SetCookie(w, &http.Cookie{
		Name:     l.cookieName(name),
		Value:    value,
		Path:     "/",
		MaxAge:   maxAge(lifetime),
		HttpOnly: true,
		Secure:   l.secure,
		SameSite: http.SameSiteLaxMode,
	})
}

func hash(id string) []byte {
	sum := sha256.Sum256([]byte(id))
	return sum[:]
}

// localPath keeps a login link from sending people to another site.
func localPath(target string) string {
	parsed, err := url.Parse(target)
	if err != nil || parsed.Scheme != "" || parsed.Host != "" || parsed.User != nil ||
		!strings.HasPrefix(target, "/") || strings.HasPrefix(target, "//") || strings.ContainsAny(target, "\\\r\n\t") {
		return "/"
	}
	return parsed.String()
}

// maxAge turns a negative lifetime into -1, which deletes the cookie.
func maxAge(lifetime time.Duration) int {
	if lifetime < 0 {
		return -1
	}
	return int(lifetime / time.Second)
}
