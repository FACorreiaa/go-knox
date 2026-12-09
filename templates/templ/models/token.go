package models

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// PersonalAccessToken is an API token. Only the hash of its secret is stored.
type PersonalAccessToken struct {
	ID         int64      `db:"id"`
	UserID     int64      `db:"user_id"`
	Name       string     `db:"name"`
	TokenHash  []byte     `db:"token_hash"`
	LastUsedAt *time.Time `db:"last_used_at"`
	ExpiresAt  *time.Time `db:"expires_at"`
	CreatedAt  time.Time  `db:"created_at"`
}

const tokenColumns = `id, user_id, name, token_hash, last_used_at, expires_at, created_at`

// CreateToken inserts t and fills in its ID and created_at.
func CreateToken(ctx context.Context, db DB, t *PersonalAccessToken) error {
	return db.QueryRow(ctx,
		`INSERT INTO personal_access_tokens (user_id, name, token_hash, expires_at)
		 VALUES ($1, $2, $3, $4) RETURNING id, created_at`,
		t.UserID, t.Name, t.TokenHash, t.ExpiresAt,
	).Scan(&t.ID, &t.CreatedAt)
}

// FindToken returns the token with this ID, or ErrNotFound.
func FindToken(ctx context.Context, db DB, id int64) (*PersonalAccessToken, error) {
	rows, err := db.Query(ctx, `SELECT `+tokenColumns+` FROM personal_access_tokens WHERE id = $1`, id)
	if err != nil {
		return nil, err
	}
	t, err := pgx.CollectExactlyOneRow(rows, pgx.RowToAddrOfStructByName[PersonalAccessToken])
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return t, nil
}

// TokenActive reports whether the token still exists and has not expired.
func TokenActive(ctx context.Context, db DB, id int64) (bool, error) {
	var ok bool
	err := db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM personal_access_tokens
		WHERE id = $1 AND (expires_at IS NULL OR expires_at > now()))`, id).Scan(&ok)
	return ok, err
}

// TouchToken sets last_used_at unless it was set within the last minute.
func TouchToken(ctx context.Context, db DB, id int64) error {
	_, err := db.Exec(ctx,
		`UPDATE personal_access_tokens SET last_used_at = now()
		 WHERE id = $1 AND (last_used_at IS NULL OR last_used_at < now() - interval '1 minute')`, id)
	return err
}

// DeleteToken removes one token.
func DeleteToken(ctx context.Context, db DB, id int64) error {
	_, err := db.Exec(ctx, `DELETE FROM personal_access_tokens WHERE id = $1`, id)
	return err
}

// DeleteUserTokens revokes every token of a user.
func DeleteUserTokens(ctx context.Context, db DB, userID int64) error {
	_, err := db.Exec(ctx, `DELETE FROM personal_access_tokens WHERE user_id = $1`, userID)
	return err
}

// DeleteExpiredTokens removes tokens whose expires_at has passed.
func DeleteExpiredTokens(ctx context.Context, db DB) (int64, error) {
	tag, err := db.Exec(ctx, `DELETE FROM personal_access_tokens WHERE expires_at < now()`)
	return tag.RowsAffected(), err
}
