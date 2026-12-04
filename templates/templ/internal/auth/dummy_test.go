package auth

import (
	"testing"

	"golang.org/x/crypto/bcrypt"
)

// An unknown email must cost as much as a real check, so the dummy hash has
// the cost HashPassword uses.
func TestDummyHashHasDefaultCost(t *testing.T) {
	cost, err := bcrypt.Cost([]byte(dummyHash))
	if err != nil {
		t.Fatal(err)
	}
	if cost != bcrypt.DefaultCost {
		t.Fatalf("dummy hash cost = %d, want %d", cost, bcrypt.DefaultCost)
	}
}
