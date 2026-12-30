package oidc

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"crypto"

	"github.com/sreevedvp/podstory/go/core"
)

// memory is a Store for tests.
type memory struct {
	mu       sync.Mutex
	users    map[string]core.Principal
	sessions map[string]string
}

func (m *memory) SaveUser(_ context.Context, issuer, subject, email string, admin bool) (core.Principal, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	user := core.Principal{ID: issuer + "|" + subject, Email: email, Admin: admin}
	m.users[user.ID] = user
	return user, nil
}

func (m *memory) CreateSession(_ context.Context, id []byte, user string, _ time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sessions[string(id)] = user
	return nil
}

func (m *memory) FindSession(_ context.Context, id []byte) (core.Principal, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	user, found := m.sessions[string(id)]
	return m.users[user], found, nil
}

func (m *memory) DeleteSession(_ context.Context, id []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.sessions, string(id))
	return nil
}

// fakeProvider signs in everyone at once as the user in claims.
type fakeProvider struct {
	*httptest.Server
	key    *rsa.PrivateKey
	claims map[string]any
	// change edits the ID token claims just before signing.
	change func(map[string]any)

	challenge, nonce string
}

func newProvider(t *testing.T) *fakeProvider {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	p := &fakeProvider{key: key, claims: map[string]any{"sub": "alice", "email": "alice@example.com", "email_verified": true}}
	mux := http.NewServeMux()
	answer := func(w http.ResponseWriter, value any) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(value)
	}
	mux.HandleFunc("GET /.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		answer(w, map[string]any{
			"issuer": p.URL, "authorization_endpoint": p.URL + "/authorize", "token_endpoint": p.URL + "/token",
			"jwks_uri": p.URL + "/keys", "id_token_signing_alg_values_supported": []string{"RS256"},
		})
	})
	mux.HandleFunc("GET /keys", func(w http.ResponseWriter, _ *http.Request) {
		answer(w, map[string]any{"keys": []any{map[string]any{
			"kty": "RSA", "alg": "RS256", "use": "sig", "kid": "1",
			"n": base64.RawURLEncoding.EncodeToString(key.N.Bytes()),
			"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.E)).Bytes()),
		}}})
	})
	mux.HandleFunc("GET /authorize", func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		if query.Get("code_challenge_method") != "S256" || query.Get("response_type") != "code" {
			http.Error(w, "PKCE is required", http.StatusBadRequest)
			return
		}
		p.challenge, p.nonce = query.Get("code_challenge"), query.Get("nonce")
		http.Redirect(w, r, query.Get("redirect_uri")+"?code=good&state="+url.QueryEscape(query.Get("state")), http.StatusFound)
	})
	mux.HandleFunc("POST /token", func(w http.ResponseWriter, r *http.Request) {
		sum := sha256.Sum256([]byte(r.FormValue("code_verifier")))
		if r.FormValue("code") != "good" || base64.RawURLEncoding.EncodeToString(sum[:]) != p.challenge {
			http.Error(w, `{"error":"invalid_grant"}`, http.StatusBadRequest)
			return
		}
		claims := map[string]any{"iss": p.URL, "aud": "podstory", "nonce": p.nonce,
			"iat": time.Now().Unix(), "exp": time.Now().Add(time.Minute).Unix()}
		for name, value := range p.claims {
			claims[name] = value
		}
		if p.change != nil {
			p.change(claims)
		}
		answer(w, map[string]any{"access_token": "x", "token_type": "Bearer", "id_token": p.sign(claims)})
	})
	p.Server = httptest.NewServer(mux)
	t.Cleanup(p.Close)
	return p
}

func (p *fakeProvider) sign(claims map[string]any) string {
	encode := func(value any) string {
		data, _ := json.Marshal(value)
		return base64.RawURLEncoding.EncodeToString(data)
	}
	content := encode(map[string]string{"alg": "RS256", "kid": "1"}) + "." + encode(claims)
	sum := sha256.Sum256([]byte(content))
	signature, _ := rsa.SignPKCS1v15(rand.Reader, p.key, crypto.SHA256, sum[:])
	return content + "." + base64.RawURLEncoding.EncodeToString(signature)
}

type site struct {
	*testing.T
	url      string
	login    *Login
	provider *fakeProvider
	store    *memory
	browser  *http.Client
}

func newSite(t *testing.T) *site {
	t.Helper()
	s := &site{T: t, provider: newProvider(t), store: &memory{users: map[string]core.Principal{}, sessions: map[string]string{}}}
	mux := http.NewServeMux()
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	s.url = server.URL
	login, err := New(Config{
		Issuer: s.provider.URL, ClientID: "podstory", ClientSecret: "secret", PublicURL: server.URL,
		AdminSubjects: []string{"root"}, Store: s.store,
	})
	if err != nil {
		t.Fatal(err)
	}
	s.login = login
	mux.Handle("/auth/", login.Handler())
	mux.Handle("/data", login.Require(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Token", login.CSRFToken(r))
		w.WriteHeader(http.StatusNoContent)
	})))
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	s.browser = newBrowser()
	return s
}

func newBrowser() *http.Client {
	jar, _ := cookiejar.New(nil)
	return &http.Client{Jar: jar}
}

func (s *site) send(browser *http.Client, method, path string, header http.Header) *http.Response {
	s.Helper()
	request, _ := http.NewRequestWithContext(s.Context(), method, s.url+path, nil)
	if header != nil {
		request.Header = header
	}
	response, err := browser.Do(request)
	if err != nil {
		s.Fatal(err)
	}
	response.Body.Close()
	return response
}

func (s *site) signIn() string {
	s.Helper()
	return s.send(s.browser, "GET", "/auth/login?return=/logs%3Fns=payments", nil).Request.URL.RequestURI()
}

func (s *site) session() string {
	address, _ := url.Parse(s.url)
	for _, cookie := range s.browser.Jar.Cookies(address) {
		if cookie.Name == "podstory-session" {
			return cookie.Value
		}
	}
	return ""
}

func TestSigningInAndOut(t *testing.T) {
	s := newSite(t)
	if got := s.send(s.browser, "GET", "/data", nil).StatusCode; got != 401 {
		t.Errorf("before login: %d", got)
	}
	if landed := s.signIn(); landed != "/logs?ns=payments" {
		t.Errorf("landed on %s", landed)
	}
	response := s.send(s.browser, "GET", "/data", nil)
	if response.StatusCode != 204 {
		t.Errorf("after login: %d", response.StatusCode)
	}
	token := response.Header.Get("Token")

	first := s.session()
	if _, stored := s.store.sessions[first]; stored || len(first) < 40 {
		t.Error("the session ID is short, or stored as it is")
	}
	s.signIn()
	if s.session() == first || len(s.store.sessions) != 1 {
		t.Error("a new login kept the old session")
	}

	if got := s.send(s.browser, "POST", "/auth/logout", nil).StatusCode; got != 403 {
		t.Errorf("logout without a token: %d", got)
	}
	if got := s.send(s.browser, "POST", "/data", http.Header{CSRFHeader: {token}}).StatusCode; got != 403 {
		t.Errorf("token of an old session: %d", got)
	}
	token = s.send(s.browser, "GET", "/data", nil).Header.Get("Token")
	kept := s.session()
	if got := s.send(s.browser, "POST", "/auth/logout", http.Header{CSRFHeader: {token}}).StatusCode; got != 204 {
		t.Errorf("logout: %d", got)
	}
	if s.session() != "" {
		t.Error("the cookie is still there")
	}
	// A copy of the cookie must be useless as well.
	stolen := http.Header{"Cookie": {"podstory-session=" + kept}}
	if got := s.send(newBrowser(), "GET", "/data", stolen).StatusCode; got != 401 {
		t.Errorf("a copied session after logout: %d", got)
	}
}

func TestUsers(t *testing.T) {
	s := newSite(t)
	s.provider.claims = map[string]any{"sub": "root", "email": "root@example.com", "email_verified": false}
	s.signIn()
	user := s.store.users[s.provider.URL+"|root"]
	if !user.Admin || user.Email != "" {
		t.Errorf("got %+v, want an admin without an unverified address", user)
	}
	s.provider.claims = map[string]any{"sub": "alice", "email": "root@example.com", "email_verified": true}
	s.signIn()
	if user := s.store.users[s.provider.URL+"|alice"]; user.Admin || user.Email == "" {
		t.Errorf("got %+v", user)
	}
}

func TestBadAnswersAreRefused(t *testing.T) {
	for name, change := range map[string]func(map[string]any){
		"another login":  func(c map[string]any) { c["nonce"] = "other" },
		"another app":    func(c map[string]any) { c["aud"] = "other" },
		"another issuer": func(c map[string]any) { c["iss"] = "https://evil.example" },
		"too old":        func(c map[string]any) { c["exp"] = time.Now().Add(-time.Hour).Unix() },
	} {
		t.Run(name, func(t *testing.T) {
			s := newSite(t)
			s.provider.change = change
			if landed := s.signIn(); landed != "/sign-in?error=failed" || s.session() != "" {
				t.Errorf("landed on %s", landed)
			}
		})
	}
	t.Run("a link from someone else", func(t *testing.T) {
		s := newSite(t)
		landed := s.send(s.browser, "GET", "/auth/callback?code=good&state=guess", nil).Request.URL.RequestURI()
		if landed != "/sign-in?error=expired" || s.session() != "" {
			t.Errorf("landed on %s", landed)
		}
	})
	t.Run("no provider", func(t *testing.T) {
		s := newSite(t)
		s.provider.Close()
		if landed := s.signIn(); landed != "/sign-in?error=provider_unavailable" {
			t.Errorf("landed on %s", landed)
		}
	})
}

func TestReturnAddressStaysHere(t *testing.T) {
	for target, want := range map[string]string{
		"/logs?ns=a&log=b/c":  "/logs?ns=a&log=b/c",
		"":                    "/",
		"https://evil.test/":  "/",
		"//evil.test":         "/",
		`/\evil.test`:         "/",
		"/\t/evil.test":       "/",
		"javascript:alert(1)": "/",
		"logs":                "/",
	} {
		if got := localPath(target); got != want {
			t.Errorf("%q became %q", target, got)
		}
	}
}

func TestCookiesOverHTTPS(t *testing.T) {
	config := Config{Issuer: "https://id.example", ClientID: "x", PublicURL: "https://logs.example.com/", Store: &memory{}}
	login, err := New(config)
	if err != nil {
		t.Fatal(err)
	}
	recorder := httptest.NewRecorder()
	login.setCookie(recorder, "session", "x", time.Hour)
	got := recorder.Header().Get("Set-Cookie")
	for _, part := range []string{"__Host-podstory-session=", "Path=/", "HttpOnly", "Secure", "SameSite=Lax"} {
		if !strings.Contains(got, part) {
			t.Errorf("%q is missing in %q", part, got)
		}
	}
	for _, address := range []string{"http://logs.example.com", "ftp://localhost", "", "https://logs.example.com/podstory"} {
		config.PublicURL = address
		if _, err := New(config); err == nil {
			t.Errorf("accepted %q", address)
		}
	}
}
