// Package models holds the database-backed domain types.
package models

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// ErrNotFound is returned when a lookup matches no row.
var ErrNotFound = errors.New("not found")

// ErrEmailTaken is returned by CreateUser when another user has the same
// email, compared case-insensitively.
var ErrEmailTaken = errors.New("email taken")

// DB is satisfied by *pgxpool.Pool and pgx.Tx.
type DB interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	Exec(ctx context.Context, sql string, arguments ...any) (pgconn.CommandTag, error)
}

type User struct {
	ID              int64      `db:"id" json:"id"`
	Name            string     `db:"name" json:"name"`
	Email           string     `db:"email" json:"email"`
	EmailVerifiedAt *time.Time `db:"email_verified_at" json:"email_verified_at"`
	Password        string     `db:"password" json:"-"`
	// SessionVersion is copied into the session at login; bumping it logs
	// out every session holding the old value.
	SessionVersion int       `db:"session_version" json:"-"`
	CreatedAt      time.Time `db:"created_at" json:"created_at"`
	UpdatedAt      time.Time `db:"updated_at" json:"updated_at"`
}

const userColumns = `id, name, email, email_verified_at, password, session_version, created_at, updated_at`

// CreateUser inserts u and fills in its ID, session version and timestamps.
// A case-insensitive duplicate email gives ErrEmailTaken.
func CreateUser(ctx context.Context, db DB, u *User) error {
	err := db.QueryRow(ctx,
		`INSERT INTO users (name, email, email_verified_at, password)
		 VALUES ($1, $2, $3, $4)
		 RETURNING id, session_version, created_at, updated_at`,
		u.Name, u.Email, u.EmailVerifiedAt, u.Password,
	).Scan(&u.ID, &u.SessionVersion, &u.CreatedAt, &u.UpdatedAt)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "users_email_lower_key" {
		return ErrEmailTaken
	}
	return err
}

func FindUser(ctx context.Context, db DB, id int64) (*User, error) {
	return findUser(ctx, db, `WHERE id = $1`, id)
}

func FindUserByEmail(ctx context.Context, db DB, email string) (*User, error) {
	return findUser(ctx, db, `WHERE lower(email) = lower($1)`, email)
}

// SessionVersionOf returns the user's current session_version, or
// pgx.ErrNoRows if the user is gone.
func SessionVersionOf(ctx context.Context, db DB, userID int64) (int, error) {
	var v int
	err := db.QueryRow(ctx, `SELECT session_version FROM users WHERE id = $1`, userID).Scan(&v)
	return v, err
}

// MarkEmailVerified sets email_verified_at, keeping an earlier value.
func MarkEmailVerified(ctx context.Context, db DB, id int64) error {
	return execOne(ctx, db,
		`UPDATE users SET email_verified_at = COALESCE(email_verified_at, now()), updated_at = now()
		 WHERE id = $1`, id)
}

// UpdatePassword stores a new password hash and bumps session_version, which
// logs out every existing session of the user.
func UpdatePassword(ctx context.Context, db DB, id int64, hash string) error {
	return execOne(ctx, db,
		`UPDATE users SET password = $2, session_version = session_version + 1, updated_at = now()
		 WHERE id = $1`, id, hash)
}

// execOne runs an UPDATE by id and returns ErrNotFound when it matched no row.
func execOne(ctx context.Context, db DB, sql string, args ...any) error {
	tag, err := db.Exec(ctx, sql, args...)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func findUser(ctx context.Context, db DB, where string, arg any) (*User, error) {
	rows, err := db.Query(ctx, `SELECT `+userColumns+` FROM users `+where, arg)
	if err != nil {
		return nil, err
	}
	u, err := pgx.CollectExactlyOneRow(rows, pgx.RowToAddrOfStructByName[User])
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return u, nil
}

type userKey struct{}

// WithUser returns a context carrying u as the current user.
func WithUser(ctx context.Context, u *User) context.Context {
	return context.WithValue(ctx, userKey{}, u)
}

// CurrentUser returns the user WithUser stored, if any.
func CurrentUser(ctx context.Context) (*User, bool) {
	u, ok := ctx.Value(userKey{}).(*User)
	return u, ok && u != nil
}
