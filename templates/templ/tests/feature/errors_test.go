package feature_test

import (
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/labstack/echo/v5"

	"app/tests"
)

func TestNotFoundHTMLvsJSON(t *testing.T) {
	c := tests.New(t)

	html := c.Get("/nope").AssertStatus(http.StatusNotFound).AssertSee("404")
	if ct := html.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
		t.Fatalf("content-type = %q", ct)
	}

	c.Get("/api/nope").AssertStatus(http.StatusNotFound).AssertJSON(map[string]any{"status": 404})
	c.GetJSON("/nope").AssertStatus(http.StatusNotFound).AssertJSON(map[string]any{"status": 404, "message": "Not Found"})
}

func TestServerErrorDoesNotLeak(t *testing.T) {
	c := tests.New(t)
	secret := errors.New("dial postgres://user:hunter2@db")
	c.Echo().GET("/boom", func(*echo.Context) error { return secret })
	c.Echo().GET("/api/boom", func(*echo.Context) error { return secret })
	c.Echo().GET("/panic", func(*echo.Context) error { panic("hunter2") })

	c.Get("/boom").AssertStatus(http.StatusInternalServerError).AssertSee("500").AssertDontSee("hunter2")
	c.Get("/api/boom").AssertStatus(http.StatusInternalServerError).
		AssertJSON(map[string]any{"status": 500, "message": "Internal Server Error"}).AssertDontSee("hunter2")
	c.Get("/panic").AssertStatus(http.StatusInternalServerError).AssertDontSee("hunter2")
}
