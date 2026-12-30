package postgres_test

import (
	"sync"
	"testing"
	"time"

	"github.com/sreevedvp/podstory/go/adapters/postgres"
	"github.com/sreevedvp/podstory/go/adapters/postgres/postgrestest"
)

func open(t *testing.T) *postgres.Store {
	t.Helper()
	store, err := postgres.Open(t.Context(), postgrestest.URL(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(store.Close)
	return store
}

func TestServersMayStartTogether(t *testing.T) {
	url := postgrestest.URL(t)
	var servers sync.WaitGroup
	for range 5 {
		servers.Go(func() {
			store, err := postgres.Open(t.Context(), url)
			if err != nil {
				t.Error(err)
				return
			}
			store.Close()
		})
	}
	servers.Wait()
}

func TestUsersAreKnownByIssuerAndSubject(t *testing.T) {
	store := open(t)
	save := func(issuer, subject, email string) string {
		user, err := store.SaveUser(t.Context(), issuer, subject, email, false)
		if err != nil {
			t.Fatal(err)
		}
		return user.ID
	}
	first := save("https://a", "1", "old@example.com")
	if save("https://a", "1", "new@example.com") != first {
		t.Error("a new email made a new user")
	}
	if save("https://b", "1", "new@example.com") == first || save("https://a", "2", "new@example.com") == first {
		t.Error("another person got the same user")
	}
}

func TestSessions(t *testing.T) {
	store := open(t)
	user, err := store.SaveUser(t.Context(), "https://a", "1", "a@example.com", true)
	if err != nil {
		t.Fatal(err)
	}
	for id, lifetime := range map[string]time.Duration{"live": time.Hour, "old": -time.Second} {
		if err := store.CreateSession(t.Context(), []byte(id), user.ID, time.Now().Add(lifetime)); err != nil {
			t.Fatal(err)
		}
	}
	find := func(id string) bool {
		t.Helper()
		got, found, err := store.FindSession(t.Context(), []byte(id))
		if err != nil {
			t.Fatal(err)
		}
		if found && got.ID != user.ID {
			t.Errorf("got %+v", got)
		}
		return found
	}
	if !find("live") || find("old") || find("unknown") {
		t.Error("wrong sessions are valid")
	}
	if err := store.SetAdmins(t.Context(), "https://a", nil); err != nil {
		t.Fatal(err)
	}
	if got, _, _ := store.FindSession(t.Context(), []byte("live")); got.Admin {
		t.Error("a removed admin is still an admin in an open session")
	}
	if err := store.DeleteSession(t.Context(), []byte("live")); err != nil || find("live") {
		t.Errorf("the session survived: %v", err)
	}
}
