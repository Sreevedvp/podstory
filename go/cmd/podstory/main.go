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

	"github.com/sreevedvp/podstory/go/adapters/httpapi"
	"github.com/sreevedvp/podstory/go/adapters/kube"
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
	if err := requireLoopback(config.Address); err != nil {
		return err
	}
	client, err := kube.NewClient(kube.ClientOptions{Context: config.KubeContext, Impersonate: config.KubeAs})
	if err != nil {
		return err
	}
	engine, err := core.New(core.Config{
		Source:     kube.NewSource(client),
		Authorizer: localAccess{},
		Audit:      logAudit{logger},
		Logger:     logger,
		Namespaces: config.Namespaces,
	})
	if err != nil {
		return err
	}
	mux := http.NewServeMux()
	mux.Handle("/api/", http.StripPrefix("/api", httpapi.New(engine, localUser{}, httpapi.Options{Logger: logger})))
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	if config.WebDir != "" {
		mux.Handle("/", webApp(config.WebDir))
	}
	return serve(ctx, logger, config.Address, securityHeaders(mux))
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
