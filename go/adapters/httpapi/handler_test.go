package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/sreevedvp/podstory/go/core"
	"github.com/sreevedvp/podstory/go/core/coretest"
	"github.com/sreevedvp/podstory/go/core/protocol"
)

// headerAuth trusts a header, which only a test may do.
type headerAuth struct{ signedOut atomic.Bool }

func (a *headerAuth) Authenticate(r *http.Request) (core.Principal, error) {
	id := r.Header.Get("X-Test-User")
	if id == "" || a.signedOut.Load() {
		return core.Principal{}, ErrUnauthenticated
	}
	return core.Principal{ID: id}, nil
}

type world struct {
	url    string
	source *coretest.Source
	access *coretest.Authorizer
	auth   *headerAuth
}

func start(t *testing.T, options Options) world {
	t.Helper()
	w := world{source: &coretest.Source{}, access: &coretest.Authorizer{}, auth: &headerAuth{}}
	engine, err := core.New(core.Config{
		Source: w.source, Authorizer: w.access, Audit: &coretest.Audit{},
		Namespaces: []string{"payments", "orders"}, RecheckInterval: 20 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.StripPrefix("/podstory", New(engine, w.auth, options)))
	t.Cleanup(server.Close)
	w.url = server.URL + "/podstory"
	w.access.Set("alice", core.ActionReadLogs, "payments", core.Decision{Allowed: true})
	return w
}

func (w world) get(t *testing.T, path, user string) (int, string) {
	t.Helper()
	request, _ := http.NewRequestWithContext(t.Context(), "GET", w.url+path, nil)
	if user != "" {
		request.Header.Set("X-Test-User", user)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, _ := io.ReadAll(response.Body)
	return response.StatusCode, strings.TrimSpace(string(body))
}

type tab struct {
	*testing.T
	socket *websocket.Conn
}

func (w world) connect(t *testing.T, header http.Header) (tab, error) {
	t.Helper()
	header.Set("X-Test-User", "alice")
	socket, _, err := websocket.Dial(t.Context(), w.url+"/stream", &websocket.DialOptions{HTTPHeader: header})
	if err != nil {
		return tab{}, err
	}
	t.Cleanup(func() { socket.CloseNow() })
	return tab{t, socket}, nil
}

func (w world) tab(t *testing.T) tab {
	t.Helper()
	tab, err := w.connect(t, http.Header{})
	if err != nil {
		t.Fatal(err)
	}
	return tab
}

func (c tab) say(text string) {
	c.Helper()
	if err := c.socket.Write(c.Context(), websocket.MessageText, []byte(text)); err != nil {
		c.Fatal(err)
	}
}

func (c tab) subscribe(id, namespace string) {
	c.Helper()
	c.say(fmt.Sprintf(`{"v":1,"type":"subscribe","id":%q,"target":{"namespace":%q,"pod":"api"}}`, id, namespace))
}

func (c tab) hear() protocol.ServerMessage {
	c.Helper()
	ctx, cancel := context.WithTimeout(c.Context(), 5*time.Second)
	defer cancel()
	_, data, err := c.socket.Read(ctx)
	if err != nil {
		c.Fatal(err)
	}
	var message protocol.ServerMessage
	if err := json.Unmarshal(data, &message); err != nil {
		c.Fatal(err)
	}
	return message
}

func (w world) log(t *testing.T, index int) *coretest.Log {
	t.Helper()
	for range 500 {
		if logs := w.source.Logs(); len(logs) > index {
			return logs[index]
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("the log was not opened")
	return nil
}

func waitClosed(t *testing.T, log *coretest.Log) {
	t.Helper()
	select {
	case <-log.Closed:
	case <-time.After(5 * time.Second):
		t.Error("the source stream is still open")
	}
}

func TestREST(t *testing.T) {
	w := start(t, Options{})
	w.source.List = []core.TargetStatus{{Target: core.Target{Namespace: "payments", Pod: "api"}, State: "running", Ready: true}}
	w.source.Pods = map[string]core.PodSnapshot{"api": {Name: "api", Node: "x", Containers: []core.ContainerSnapshot{
		{Name: "api", State: core.ContainerState{Kind: core.StateRunning}}}}}
	for _, test := range []struct {
		path, user string
		status     int
		body       string
	}{
		{"/namespaces", "", 401, `"unauthenticated"`},
		{"/namespaces/payments/pods", "", 401, `"unauthenticated"`},
		{"/stream", "", 401, `"unauthenticated"`},
		{"/namespaces", "alice", 200, `[{"name":"payments"}]`},
		{"/namespaces", "bob", 200, `[]`},
		{"/namespaces/payments/pods", "alice", 200, `"pod":"api"`},
		{"/namespaces/orders/pods", "alice", 403, `"forbidden"`},
		{"/namespaces/payments/pods", "bob", 403, `"forbidden"`},
		{"/namespaces/Not_Valid/pods", "alice", 400, `"bad_request"`},
		{"/presets", "alice", 200, `"id":"why-did-it-crash"`},
		{"/namespaces/payments/presets/unhealthy-pods", "alice", 200, `{"pods":[]}`},
		{"/namespaces/payments/presets/unhealthy-pods", "bob", 403, `"forbidden"`},
		{"/namespaces/payments/presets/nope", "alice", 400, `"bad_request"`},
		{"/namespaces/payments/presets/why-did-it-crash", "alice", 400, `"bad_request"`},
		{"/namespaces/payments/pods/api/story", "alice", 200, `"rule":"healthy"`},
		{"/namespaces/payments/pods/api/story", "bob", 403, `"forbidden"`},
		{"/namespaces/payments/pods/gone/story", "alice", 404, `"not_found"`},
	} {
		status, body := w.get(t, test.path, test.user)
		if status != test.status || !strings.Contains(body, test.body) {
			t.Errorf("%s as %q: %d %s", test.path, test.user, status, body)
		}
	}
}

func TestStream(t *testing.T) {
	w := start(t, Options{})
	c := w.tab(t)
	c.subscribe("s1", "payments")
	log := w.log(t, 0)
	if log.Options.Tail != defaultTail || !log.Options.Follow {
		t.Errorf("options %+v", log.Options)
	}
	go log.Write("2026-12-30T15:30:00Z started\n")
	if m := c.hear(); m.Type != "lines" || m.ID != "s1" || m.Lines[0].Text != "started" {
		t.Errorf("got %+v", m)
	}
	c.subscribe("s2", "orders")
	if m := c.hear(); m.Type != "error" || m.ID != "s2" || m.Code != "forbidden" {
		t.Errorf("got %+v", m)
	}
	c.say(`{"v":1,"type":"nonsense","id":"s3"}`)
	if m := c.hear(); m.Type != "error" || m.ID != "s3" || m.Code != "bad_request" {
		t.Errorf("got %+v", m)
	}
	c.say(`{"v":1,"type":"unsubscribe","id":"s1"}`)
	waitClosed(t, log)
	// The ID can be used again, and a log that ends says so.
	c.subscribe("s1", "payments")
	w.log(t, 1).End(nil)
	if m := c.hear(); m.Type != "end" || m.Reason != core.EndCompleted {
		t.Errorf("got %+v", m)
	}
}

func TestClosingTheTabStopsTheSource(t *testing.T) {
	w := start(t, Options{})
	for name, leave := range map[string]func(tab){
		"politely": func(c tab) { c.socket.Close(websocket.StatusNormalClosure, "") },
		"abruptly": func(c tab) { c.socket.CloseNow() },
	} {
		t.Run(name, func(t *testing.T) {
			before := len(w.source.Logs())
			c := w.tab(t)
			c.subscribe("s1", "payments")
			log := w.log(t, before)
			leave(c)
			waitClosed(t, log)
		})
	}
}

func TestRevokedGrantEndsTheStream(t *testing.T) {
	w := start(t, Options{})
	c := w.tab(t)
	c.subscribe("s1", "payments")
	log := w.log(t, 0)
	w.access.Set("alice", core.ActionReadLogs, "payments", core.Decision{})
	if m := c.hear(); m.Type != "end" || m.Reason != core.EndGrantRevoked {
		t.Errorf("got %+v", m)
	}
	waitClosed(t, log)
}

func TestSigningOutEndsTheStream(t *testing.T) {
	w := start(t, Options{SessionRecheck: 20 * time.Millisecond})
	c := w.tab(t)
	c.subscribe("s1", "payments")
	log := w.log(t, 0)
	w.auth.signedOut.Store(true)
	if m := c.hear(); m.Type != "end" || m.Reason != core.EndSessionEnded {
		t.Errorf("got %+v", m)
	}
	waitClosed(t, log)
	if _, _, err := c.socket.Read(t.Context()); websocket.CloseStatus(err) != closeSignedOut {
		t.Errorf("closed with %v", err)
	}
}

func TestStreamLimits(t *testing.T) {
	w := start(t, Options{MaxStreams: 1})
	c := w.tab(t)
	c.subscribe("s1", "payments")
	log := w.log(t, 0)
	c.subscribe("s2", "payments")
	if m := c.hear(); m.ID != "s2" || m.Code != protocol.CodeTooManyStreams {
		t.Errorf("got %+v", m)
	}
	c.subscribe("s1", "payments")
	if _, _, err := c.socket.Read(t.Context()); websocket.CloseStatus(err) != websocket.StatusPolicyViolation {
		t.Errorf("a repeated id: %v", err)
	}
	waitClosed(t, log)
}

func TestOrigin(t *testing.T) {
	w := start(t, Options{AllowedOrigins: []string{"https://app.example.com"}})
	for origin, allowed := range map[string]bool{
		"":                                     true,
		strings.TrimSuffix(w.url, "/podstory"): true,
		"https://app.example.com":              true,
		"http://app.example.com":               false,
		"https://evil.example":                 false,
		"null":                                 false,
	} {
		header := http.Header{}
		if origin != "" {
			header.Set("Origin", origin)
		}
		if _, err := w.connect(t, header); (err == nil) != allowed {
			t.Errorf("origin %q: %v", origin, err)
		}
	}
}
