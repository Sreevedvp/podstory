package main

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"

	"github.com/sreevedvp/podstory/go/core"
)

// Until login and grants exist (phases 5 and 6), everyone who can reach the
// server is the same person, so it only listens on this computer.

func requireLoopback(address string) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return err
	}
	if ip := net.ParseIP(host); host != "localhost" && (ip == nil || !ip.IsLoopback()) {
		return errors.New("without login, PodStory only listens on localhost")
	}
	return nil
}

type localUser struct{}

func (localUser) Authenticate(*http.Request) (core.Principal, error) {
	return core.Principal{ID: "local"}, nil
}

type localAccess struct{}

func (localAccess) Authorize(_ context.Context, p core.Principal, a core.Action, _ core.Resource) (core.Decision, error) {
	return core.Decision{Allowed: p.ID == "local" && a == core.ActionReadLogs}, nil
}

type logAudit struct{ logger *slog.Logger }

func (l logAudit) Record(_ context.Context, e core.AuditEvent) error {
	l.logger.Info("audit", "user", e.Principal.ID, "action", e.Action, "namespace", e.Resource.Namespace, "pod", e.Resource.Pod)
	return nil
}
