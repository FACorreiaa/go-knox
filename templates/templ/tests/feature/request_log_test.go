package feature_test

import (
	"bytes"
	"github.com/labstack/echo/v5"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"app/services"
	"app/tests"
)

func TestRequestLogRedactsResetToken(t *testing.T) {
	var buf bytes.Buffer
	c := tests.New(t, tests.WithServices(func(s *services.Services) {
		s.Log = slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelInfo}))
	}))
	const token = "s3cr3tResetTokenValue"
	c.Get("/reset-password/" + token + "?email=ada.lovelace%40example.com")
	// No such route for POST: logged as REQUEST_ERROR, which redacts too.
	c.PostForm("/reset-password/"+token+"?email=ada.lovelace%40example.com", nil)
	c.Get("/up").AssertOK()

	out := buf.String()
	for _, secret := range []string{token, "ada.lovelace", "example.com"} {
		if strings.Contains(out, secret) {
			t.Fatalf("request log contains %q:\n%s", secret, out)
		}
	}
	if !strings.Contains(out, "uri=/reset-password/[redacted]") {
		t.Fatalf("reset request not logged with a redacted uri:\n%s", out)
	}
	if strings.Count(out, "uri=/reset-password/[redacted]") != 2 || !strings.Contains(out, "REQUEST_ERROR") {
		t.Fatalf("want a redacted REQUEST and REQUEST_ERROR:\n%s", out)
	}
	if !strings.Contains(out, "/up") {
		t.Fatalf("/up not logged:\n%s", out)
	}
}

// A panic is logged by the error handler, not the request logger, and must
// redact a reset token in the path the same way.
func TestPanicLogRedactsResetToken(t *testing.T) {
	var buf bytes.Buffer
	c := tests.New(t, tests.WithServices(func(s *services.Services) {
		s.Log = slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelInfo}))
	}))
	const token = "s3cr3tResetTokenValue"
	c.Echo().GET("/reset-password/:token/boom", func(*echo.Context) error { panic("boom") })
	c.Get("/reset-password/" + token + "/boom").AssertStatus(http.StatusInternalServerError)

	out := buf.String()
	if strings.Contains(out, token) {
		t.Fatalf("panic log contains the reset token:\n%s", out)
	}
	if !strings.Contains(out, "msg=panic") || !strings.Contains(out, "path=/reset-password/[redacted]") {
		t.Fatalf("panic not logged with a redacted path:\n%s", out)
	}
}
