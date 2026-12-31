// Command podstory is the PodStory server.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/sreevedvp/podstory/go/adapters/kube"
	"github.com/sreevedvp/podstory/go/adapters/oidc"
	"github.com/sreevedvp/podstory/go/adapters/postgres"
	"github.com/sreevedvp/podstory/go/core"
)

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, logger); err != nil {
		logger.Error("podstory stopped", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, logger *slog.Logger) error {
	config, err := loadConfig(os.Getenv)
	if err != nil {
		return err
	}
	client, err := kube.NewClient(kube.ClientOptions{Context: config.KubeContext, Impersonate: config.KubeAs})
	if err != nil {
		return err
	}
	store, err := openStore(ctx, logger, config.DatabaseURL)
	if err != nil {
		return err
	}
	defer store.Close()
	if err := store.SetAdmins(ctx, config.Issuer, config.AdminSubjects); err != nil {
		return err
	}
	login, err := oidc.New(oidc.Config{
		Issuer:        config.Issuer,
		ClientID:      config.ClientID,
		ClientSecret:  config.ClientSecret,
		PublicURL:     config.PublicURL,
		AdminSubjects: config.AdminSubjects,
		Store:         store,
		Logger:        logger,
	})
	if err != nil {
		return err
	}
	engine, err := core.New(core.Config{
		Source:     kube.NewSource(client),
		Authorizer: store,
		Audit:      store,
		Logger:     logger,
		Namespaces: config.Namespaces,
	})
	if err != nil {
		return err
	}
	return serve(ctx, logger, config.Address, routes(config, logger, engine, login, store))
}

// openStore waits a little for the database, which often starts together with the
// server.
func openStore(ctx context.Context, logger *slog.Logger, url string) (*postgres.Store, error) {
	deadline := time.Now().Add(time.Minute)
	for {
		store, err := postgres.Open(ctx, url)
		if err == nil || time.Now().After(deadline) {
			return store, err
		}
		logger.Info("waiting for the database", "error", err)
		select {
		case <-time.After(2 * time.Second):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

func serve(ctx context.Context, logger *slog.Logger, address string, handler http.Handler) error {
	server := &http.Server{
		Addr:              address,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
		// Open streams end with ctx. Shutdown does not wait for them itself.
		BaseContext: func(net.Listener) context.Context { return ctx },
	}
	failed := make(chan error, 1)
	go func() {
		logger.Info("listening", "address", address)
		failed <- server.ListenAndServe()
	}()
	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}
	deadline, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := server.Shutdown(deadline); err != nil && !errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	return nil
}
