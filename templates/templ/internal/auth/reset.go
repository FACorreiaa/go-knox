package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"app/models"
)

// ResetTokenLifetime is how long a password reset token stays valid.
const ResetTokenLifetime = 60 * time.Minute

// ErrInvalidResetToken covers a missing, expired, mismatched or reused token.
var ErrInvalidResetToken = errors.New("invalid password reset token")

// CreateResetToken makes a new reset token for email and stores its sha256,
// replacing any earlier token for that address. It returns the plaintext
// token, which exists nowhere else.
func CreateResetToken(ctx context.Context, db models.DB, email string) (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	sum := sha256.Sum256([]byte(token))
	_, err := db.Exec(ctx,
		`INSERT INTO password_reset_tokens (email, token_hash, created_at) VALUES ($1, $2, now())
		 ON CONFLICT (email) DO UPDATE SET token_hash = EXCLUDED.token_hash, created_at = EXCLUDED.created_at`,
		strings.ToLower(email), sum[:])
	return token, err
}

// ConsumeResetToken checks token against the stored hash for email (any
// case) and deletes the row. It runs in tx so a later failure in the same
// transaction puts the token back.
func ConsumeResetToken(ctx context.Context, tx pgx.Tx, email, token string) error {
	var hash []byte
	var fresh bool
	// FOR UPDATE: two concurrent requests with one token cannot both pass.
	err := tx.QueryRow(ctx,
		`SELECT token_hash, created_at >= now() - $2::interval FROM password_reset_tokens
		 WHERE email = lower($1) FOR UPDATE`,
		email, ResetTokenLifetime.String()).Scan(&hash, &fresh)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrInvalidResetToken
	}
	if err != nil {
		return err
	}
	sum := sha256.Sum256([]byte(token))
	if !fresh || subtle.ConstantTimeCompare(hash, sum[:]) != 1 {
		return ErrInvalidResetToken
	}
	_, err = tx.Exec(ctx, `DELETE FROM password_reset_tokens WHERE email = lower($1)`, email)
	return err
}
