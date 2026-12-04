// Package factories builds model fixtures for tests and seeders.
package factories

import (
	"context"
	"fmt"
	"sync/atomic"

	"golang.org/x/crypto/bcrypt"

	"app/models"
)

var counter atomic.Int64

// User builds (without saving) a user numbered n. The password is "password".
// Cost 4 is bcrypt's minimum, which keeps tests fast.
func User(n int, overrides ...func(*models.User)) models.User {
	hash, err := bcrypt.GenerateFromPassword([]byte("password"), 4)
	if err != nil {
		panic(fmt.Sprintf("factories: bcrypt: %v", err))
	}
	u := models.User{
		Name:     fmt.Sprintf("Test User %d", n),
		Email:    fmt.Sprintf("user%d@example.com", n),
		Password: string(hash),
	}
	for _, o := range overrides {
		o(&u)
	}
	return u
}

// CreateUser builds a user with the next unique number and inserts it.
func CreateUser(ctx context.Context, db models.DB, overrides ...func(*models.User)) (*models.User, error) {
	u := User(int(counter.Add(1)), overrides...)
	if err := models.CreateUser(ctx, db, &u); err != nil {
		return nil, err
	}
	return &u, nil
}
