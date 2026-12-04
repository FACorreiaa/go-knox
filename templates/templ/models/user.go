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
	CreatedAt       time.Time  `db:"created_at" json:"created_at"`
	UpdatedAt       time.Time  `db:"updated_at" json:"updated_at"`
}

const userColumns = `id, name, email, email_verified_at, password, created_at, updated_at`

// CreateUser inserts u and fills in its ID and timestamps.
func CreateUser(ctx context.Context, db DB, u *User) error {
	return db.QueryRow(ctx,
		`INSERT INTO users (name, email, email_verified_at, password)
		 VALUES ($1, $2, $3, $4)
		 RETURNING id, created_at, updated_at`,
		u.Name, u.Email, u.EmailVerifiedAt, u.Password,
	).Scan(&u.ID, &u.CreatedAt, &u.UpdatedAt)
}

func FindUser(ctx context.Context, db DB, id int64) (*User, error) {
	return findUser(ctx, db, `WHERE id = $1`, id)
}

func FindUserByEmail(ctx context.Context, db DB, email string) (*User, error) {
	return findUser(ctx, db, `WHERE email = $1`, email)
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
