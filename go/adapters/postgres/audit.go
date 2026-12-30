package postgres

import (
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/sreevedvp/podstory/go/core"
)

// AuditEntry is a stored audit event.
type AuditEntry struct {
	ID        int64
	Email     string
	Action    string
	Namespace string
	Pod       string
	At        time.Time
	Details   map[string]string
}

// AuditFilter selects entries. Entries come newest first.
type AuditFilter struct {
	// Namespace is empty for all namespaces that the reader may see.
	Namespace string
	// Before continues a list after the entry with this ID. Zero starts at the end.
	Before int64
	Limit  int
}

type executor interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

func record(ctx context.Context, db executor, event core.AuditEvent) error {
	details := map[string]string{}
	for name, value := range event.Details {
		details[name] = value
	}
	if event.Resource.Container != "" {
		details["container"] = event.Resource.Container
	}
	_, err := db.Exec(ctx, "INSERT INTO audit_events (user_id, action, namespace, pod, at, details) VALUES ($1, $2, $3, $4, $5, $6)",
		event.Principal.ID, event.Action, event.Resource.Namespace, event.Resource.Pod, event.At, details)
	return err
}

// Record implements core.AuditSink.
func (s *Store) Record(ctx context.Context, event core.AuditEvent) error {
	return record(ctx, s.pool, event)
}

// ListAudit returns what the actor may see: everything for an admin, and owned
// namespaces for an owner. Anyone else gets core.ErrForbidden.
func (s *Store) ListAudit(ctx context.Context, actor core.Principal, filter AuditFilter) ([]AuditEntry, error) {
	var namespaces []string
	if !actor.Admin {
		own, err := ownGrants(ctx, s.pool, actor.ID, false)
		if err != nil {
			return nil, err
		}
		for _, grant := range own {
			if core.DecideByGrants(actor, core.ActionReadAudit, grant.Namespace, own, time.Now()).Allowed {
				namespaces = append(namespaces, grant.Namespace)
			}
		}
		if len(namespaces) == 0 {
			return nil, core.ErrForbidden
		}
	}
	if filter.Namespace != "" && !actor.Admin && !slices.Contains(namespaces, filter.Namespace) {
		return nil, core.ErrForbidden
	}
	rows, err := s.pool.Query(ctx, `
		SELECT a.id, u.email, a.action, a.namespace, a.pod, a.at, a.details
		FROM audit_events a JOIN users u ON u.id = a.user_id
		WHERE ($1 OR a.namespace = ANY($2)) AND ($3 = '' OR a.namespace = $3) AND ($4 = 0 OR a.id < $4)
		ORDER BY a.id DESC LIMIT $5`, actor.Admin, namespaces, filter.Namespace, filter.Before, filter.Limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	entries := []AuditEntry{}
	for rows.Next() {
		var entry AuditEntry
		if err := rows.Scan(&entry.ID, &entry.Email, &entry.Action, &entry.Namespace, &entry.Pod, &entry.At, &entry.Details); err != nil {
			return nil, err
		}
		entries = append(entries, entry)
	}
	return entries, rows.Err()
}
