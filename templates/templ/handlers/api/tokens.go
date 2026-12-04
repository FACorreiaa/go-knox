// Package api holds the handlers of the JSON API under /api.
package api

import (
	"errors"
	"net/http"
	"strings"

	"github.com/labstack/echo/v5"

	"app/internal/auth"
	"app/models"
	"app/services"
)

type tokenRequest struct {
	Email      string `json:"email"`
	Password   string `json:"password"`
	DeviceName string `json:"device_name"`
}

// CreateToken exchanges credentials for a new API token.
func CreateToken(s *services.Services) echo.HandlerFunc {
	return func(c *echo.Context) error {
		var req tokenRequest
		if err := c.Bind(&req); err != nil {
			return echo.NewHTTPError(http.StatusUnprocessableEntity, "The email, password and device_name fields are required.")
		}
		req.DeviceName = strings.TrimSpace(req.DeviceName)
		if strings.TrimSpace(req.Email) == "" || req.Password == "" || req.DeviceName == "" {
			return echo.NewHTTPError(http.StatusUnprocessableEntity, "The email, password and device_name fields are required.")
		}
		ctx := c.Request().Context()
		u, err := auth.Attempt(ctx, s.DB, strings.TrimSpace(req.Email), req.Password)
		if errors.Is(err, auth.ErrInvalidCredentials) {
			return echo.NewHTTPError(http.StatusUnprocessableEntity, "The provided credentials are incorrect.")
		}
		if err != nil {
			return err
		}
		plain, err := auth.IssueToken(ctx, s.DB, u.ID, req.DeviceName, nil)
		if err != nil {
			return err
		}
		return c.JSON(http.StatusCreated, map[string]string{"token": plain})
	}
}

// RevokeCurrentToken deletes the token the request used.
func RevokeCurrentToken(s *services.Services) echo.HandlerFunc {
	return func(c *echo.Context) error {
		t, ok := auth.CurrentToken(c.Request().Context())
		if !ok {
			return echo.NewHTTPError(http.StatusUnauthorized, "Unauthenticated.")
		}
		if err := models.DeleteToken(c.Request().Context(), s.DB, t.ID); err != nil {
			return err
		}
		return c.NoContent(http.StatusNoContent)
	}
}

// User answers with the token's user.
func User() echo.HandlerFunc {
	return func(c *echo.Context) error {
		u, ok := models.CurrentUser(c.Request().Context())
		if !ok {
			return echo.NewHTTPError(http.StatusUnauthorized, "Unauthenticated.")
		}
		return c.JSON(http.StatusOK, u)
	}
}
