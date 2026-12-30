package main

import (
	"context"
	"log/slog"

	"github.com/sreevedvp/podstory/go/core"
)

// Phase 6 replaces both types with grants and audit events in PostgreSQL.

// everyoneSignedIn lets each user read the configured namespaces.
type everyoneSignedIn struct{}

func (everyoneSignedIn) Authorize(_ context.Context, _ core.Principal, action core.Action, _ core.Resource) (core.Decision, error) {
	return core.Decision{Allowed: action == core.ActionReadLogs}, nil
}

type logAudit struct{ logger *slog.Logger }

func (l logAudit) Record(_ context.Context, e core.AuditEvent) error {
	l.logger.Info("audit", "user", e.Principal.ID, "action", e.Action, "namespace", e.Resource.Namespace, "pod", e.Resource.Pod)
	return nil
}
