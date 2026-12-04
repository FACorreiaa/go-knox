package policies_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/labstack/echo/v5"

	"app/models"
	"app/policies"
	"app/tests"
)

func TestUpdateUserPolicy(t *testing.T) {
	ctx := context.Background()
	self := &models.User{ID: 1}
	other := &models.User{ID: 2}
	if err := policies.UpdateUser(ctx, self, self); err != nil {
		t.Fatalf("self: got %v, want nil", err)
	}
	if err := policies.UpdateUser(ctx, self, other); !errors.Is(err, policies.ErrForbidden) {
		t.Fatalf("other: got %v, want ErrForbidden", err)
	}
}

func TestForbiddenPolicyErrorRenders403(t *testing.T) {
	c := tests.New(t)
	c.Echo().GET("/test/forbidden", func(*echo.Context) error {
		return fmt.Errorf("update user: %w", policies.ErrForbidden)
	})
	c.Get("/test/forbidden").AssertStatus(http.StatusForbidden).AssertSee("403")
	c.GetJSON("/test/forbidden").AssertStatus(http.StatusForbidden).
		AssertJSON(map[string]any{"status": 403, "message": "Forbidden"})
}
