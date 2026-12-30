// Package postgrestest gives each test its own empty database.
package postgrestest

import (
	"context"
	"crypto/rand"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

// URL creates a database and removes it after the test. It skips the test if
// PODSTORY_TEST_DATABASE_URL is not set.
func URL(t *testing.T) string {
	t.Helper()
	base := os.Getenv("PODSTORY_TEST_DATABASE_URL")
	if base == "" {
		t.Skip("PODSTORY_TEST_DATABASE_URL is not set")
	}
	name := "test_" + strings.ToLower(rand.Text())
	run := func(statement string) {
		connection, err := pgx.Connect(context.Background(), base)
		if err != nil {
			t.Fatal(err)
		}
		defer connection.Close(context.Background())
		if _, err := connection.Exec(context.Background(), statement); err != nil {
			t.Fatal(err)
		}
	}
	run("CREATE DATABASE " + name)
	t.Cleanup(func() { run("DROP DATABASE " + name + " WITH (FORCE)") })
	parsed, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	parsed.Path = "/" + name
	return parsed.String()
}
