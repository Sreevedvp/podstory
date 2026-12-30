package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/sreevedvp/podstory/go/core"
)

var (
	// ErrUnknownPerson means that nobody with this address has signed in, or that
	// several people have it.
	ErrUnknownPerson = errors.New("no single user has this address")
	// ErrTooLong means that a grant would outlast the access of its giver.
	ErrTooLong = errors.New("the grant would last longer than the giver's own access")
)

var (
	_ core.Authorizer = (*Store)(nil)
	_ core.AuditSink  = (*Store)(nil)
)

// Grant is a stored grant with the people it concerns.
type Grant struct {
	core.Grant
	ID        string
	Email     string
	GrantedBy string
	CreatedAt time.Time
	// Manageable tells whether the person who asked may revoke it.
	Manageable bool
}

// NewGrant is a request to give someone access.
type NewGrant struct {
	core.Grant
	Email string
}

type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// ownGrants loads what a user holds. With lock, they cannot be revoked before the
// transaction ends.
func ownGrants(ctx context.Context, db querier, userID string, lock bool) ([]core.Grant, error) {
	query := `SELECT namespace, role, expires_at FROM grants
		WHERE user_id = $1 AND revoked_at IS NULL AND (expires_at IS NULL OR expires_at > now())`
	if lock {
		query += " FOR SHARE"
	}
	rows, err := db.Query(ctx, query, userID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (core.Grant, error) {
		var grant core.Grant
		var expiresAt *time.Time
		err := row.Scan(&grant.Namespace, &grant.Role, &expiresAt)
		grant.ExpiresAt = orZero(expiresAt)
		return grant, err
	})
}

// Authorize implements core.Authorizer.
func (s *Store) Authorize(ctx context.Context, principal core.Principal, action core.Action, resource core.Resource) (core.Decision, error) {
	grants, err := ownGrants(ctx, s.pool, principal.ID, false)
	if err != nil {
		return core.Decision{}, err
	}
	return core.DecideByGrants(principal, action, resource.Namespace, grants, time.Now()), nil
}

// Managed returns which of the namespaces the principal may give access to, and
// until when.
func (s *Store) Managed(ctx context.Context, principal core.Principal, namespaces []string) ([]core.NamespaceAccess, error) {
	grants, err := ownGrants(ctx, s.pool, principal.ID, false)
	if err != nil {
		return nil, err
	}
	managed := []core.NamespaceAccess{}
	for _, namespace := range namespaces {
		if decision := core.DecideByGrants(principal, core.ActionGrantViewer, namespace, grants, time.Now()); decision.Allowed {
			managed = append(managed, core.NamespaceAccess{Name: namespace, ExpiresAt: decision.ExpiresAt})
		}
	}
	return managed, nil
}

// CreateGrant gives access, if the actor may do so. The grant and its audit record
// are written together or not at all.
func (s *Store) CreateGrant(ctx context.Context, actor core.Principal, grant NewGrant) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		own, err := ownGrants(ctx, tx, actor.ID, true)
		if err != nil {
			return err
		}
		now := time.Now()
		decision := core.DecideByGrants(actor, grant.Role.ManageAction(), grant.Namespace, own, now)
		if !grant.Role.Valid() || !decision.Allowed {
			return core.ErrForbidden
		}
		if !grant.ExpiresAt.IsZero() && !grant.ExpiresAt.After(now) {
			return fmt.Errorf("%w: the end is in the past", core.ErrInvalid)
		}
		if !decision.ExpiresAt.IsZero() && (grant.ExpiresAt.IsZero() || grant.ExpiresAt.After(decision.ExpiresAt)) {
			return ErrTooLong
		}
		// Only now, so that people without this right cannot test addresses.
		rows, err := tx.Query(ctx, "SELECT id::text FROM users WHERE lower(email) = lower($1) AND email <> ''", grant.Email)
		if err != nil {
			return err
		}
		userIDs, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		if len(userIDs) != 1 {
			return ErrUnknownPerson
		}
		var expiresAt *time.Time
		if !grant.ExpiresAt.IsZero() {
			expiresAt = &grant.ExpiresAt
		}
		if _, err := tx.Exec(ctx, `INSERT INTO grants (user_id, namespace, role, granted_by, expires_at)
			VALUES ($1, $2, $3, $4, $5)`, userIDs[0], grant.Namespace, grant.Role, actor.ID, expiresAt); err != nil {
			return err
		}
		return record(ctx, tx, grantEvent(actor, "grant.create", grant.Email, grant.Grant, now))
	})
}

// RevokeGrant ends a grant at once. Revoking it a second time changes nothing.
func (s *Store) RevokeGrant(ctx context.Context, actor core.Principal, id string) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		own, err := ownGrants(ctx, tx, actor.ID, false)
		if err != nil {
			return err
		}
		var grant core.Grant
		var email string
		var expiresAt, revokedAt *time.Time
		err = tx.QueryRow(ctx, `
			SELECT g.namespace, g.role, g.expires_at, g.revoked_at, u.email FROM grants g JOIN users u ON u.id = g.user_id
			WHERE g.id::text = $1 FOR UPDATE OF g`, id).Scan(&grant.Namespace, &grant.Role, &expiresAt, &revokedAt, &email)
		if errors.Is(err, pgx.ErrNoRows) {
			return core.ErrNotFound
		}
		if err != nil {
			return err
		}
		now := time.Now()
		if !core.DecideByGrants(actor, grant.Role.ManageAction(), grant.Namespace, own, now).Allowed {
			return core.ErrForbidden
		}
		if revokedAt != nil {
			return nil
		}
		if _, err := tx.Exec(ctx, "UPDATE grants SET revoked_at = now() WHERE id::text = $1", id); err != nil {
			return err
		}
		grant.ExpiresAt = orZero(expiresAt)
		return record(ctx, tx, grantEvent(actor, "grant.revoke", email, grant, now))
	})
}

// ListGrants returns the active grants that the actor manages, and the actor's own.
func (s *Store) ListGrants(ctx context.Context, actor core.Principal) ([]Grant, error) {
	own, err := ownGrants(ctx, s.pool, actor.ID, false)
	if err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `
		SELECT g.id::text, g.namespace, g.role, g.expires_at, g.created_at, u.email, b.email, g.user_id::text = $1
		FROM grants g JOIN users u ON u.id = g.user_id JOIN users b ON b.id = g.granted_by
		WHERE g.revoked_at IS NULL AND (g.expires_at IS NULL OR g.expires_at > now())
		ORDER BY g.namespace, u.email, g.created_at`, actor.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []Grant{}
	now := time.Now()
	for rows.Next() {
		var grant Grant
		var expiresAt *time.Time
		var mine bool
		if err := rows.Scan(&grant.ID, &grant.Namespace, &grant.Role, &expiresAt, &grant.CreatedAt, &grant.Email, &grant.GrantedBy, &mine); err != nil {
			return nil, err
		}
		grant.ExpiresAt = orZero(expiresAt)
		grant.Manageable = core.DecideByGrants(actor, grant.Role.ManageAction(), grant.Namespace, own, now).Allowed
		// Owners see everyone in their namespace, also the other owners.
		visible := mine || core.DecideByGrants(actor, core.ActionReadAudit, grant.Namespace, own, now).Allowed
		if visible {
			list = append(list, grant)
		}
	}
	return list, rows.Err()
}

func grantEvent(actor core.Principal, action, email string, grant core.Grant, at time.Time) core.AuditEvent {
	details := map[string]string{"person": email, "role": string(grant.Role)}
	if !grant.ExpiresAt.IsZero() {
		details["expiresAt"] = grant.ExpiresAt.UTC().Format(time.RFC3339)
	}
	return core.AuditEvent{Principal: actor, Action: action, Resource: core.Resource{Namespace: grant.Namespace}, At: at, Details: details}
}

func orZero(at *time.Time) time.Time {
	if at == nil {
		return time.Time{}
	}
	return *at
}
