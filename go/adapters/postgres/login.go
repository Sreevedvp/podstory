package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/sreevedvp/podstory/go/core"
)

// SaveUser creates or updates the user with this issuer and subject.
func (s *Store) SaveUser(ctx context.Context, issuer, subject, email string, admin bool) (core.Principal, error) {
	principal := core.Principal{Email: email, Admin: admin}
	err := s.pool.QueryRow(ctx, `
		INSERT INTO users (issuer, subject, email, is_admin) VALUES ($1, $2, $3, $4)
		ON CONFLICT (issuer, subject) DO UPDATE SET email = excluded.email, is_admin = excluded.is_admin
		RETURNING id::text`, issuer, subject, email, admin).Scan(&principal.ID)
	return principal, err
}

// SetAdmins makes exactly these users admins. Run it at start, so that removing
// someone from the configuration also affects sessions that are already open.
func (s *Store) SetAdmins(ctx context.Context, issuer string, subjects []string) error {
	if subjects == nil {
		// A nil slice becomes NULL, which equals nothing and would change nobody.
		subjects = []string{}
	}
	_, err := s.pool.Exec(ctx, `
		UPDATE users SET is_admin = (issuer = $1 AND subject = ANY($2))
		WHERE is_admin <> (issuer = $1 AND subject = ANY($2))`, issuer, subjects)
	return err
}

// CreateSession stores a session and removes the ones that have expired.
func (s *Store) CreateSession(ctx context.Context, idHash []byte, userID string, expiresAt time.Time) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "DELETE FROM sessions WHERE expires_at <= now()"); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, "INSERT INTO sessions (id_hash, user_id, expires_at) VALUES ($1, $2, $3)", idHash, userID, expiresAt)
		return err
	})
}

// FindSession returns the user of a session. Found is false if there is no such
// session or it has expired.
func (s *Store) FindSession(ctx context.Context, idHash []byte) (principal core.Principal, found bool, err error) {
	err = s.pool.QueryRow(ctx, `
		SELECT u.id::text, u.email, u.is_admin FROM sessions s JOIN users u ON u.id = s.user_id
		WHERE s.id_hash = $1 AND s.expires_at > now()`, idHash).
		Scan(&principal.ID, &principal.Email, &principal.Admin)
	if errors.Is(err, pgx.ErrNoRows) {
		return core.Principal{}, false, nil
	}
	return principal, err == nil, err
}

func (s *Store) DeleteSession(ctx context.Context, idHash []byte) error {
	_, err := s.pool.Exec(ctx, "DELETE FROM sessions WHERE id_hash = $1", idHash)
	return err
}
