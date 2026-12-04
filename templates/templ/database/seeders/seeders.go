// Package seeders lists the database seeders, registered by hand.
package seeders

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5/pgxpool"

	"app/database/factories"
	"app/models"
)

type Seeder struct {
	Name string
	Run  func(ctx context.Context, db *pgxpool.Pool) error
}

// All is every seeder, in run order.
var All = []Seeder{
	{Name: "database", Run: database},
}

// database creates the default test user. It is safe to run repeatedly.
func database(ctx context.Context, db *pgxpool.Pool) error {
	_, err := models.FindUserByEmail(ctx, db, "test@example.com")
	if err == nil {
		return nil
	}
	if !errors.Is(err, models.ErrNotFound) {
		return err
	}
	_, err = factories.CreateUser(ctx, db, func(u *models.User) {
		u.Name = "Test User"
		u.Email = "test@example.com"
	})
	return err
}
