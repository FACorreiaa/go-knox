package feature_test

import (
	"bytes"
	"strings"
	"testing"

	"app/bootstrap"
	"app/commands"
	"app/tests"
)

func TestAPIVersion(t *testing.T) {
	c := tests.New(t)
	r := c.GetJSON("/api/version").AssertOK().AssertJSON(map[string]any{"app": tests.AppName})
	if !strings.Contains(r.Body, `"go"`) {
		t.Fatalf("missing go key: %s", r.Body)
	}
}

func TestRouteListIncludesUp(t *testing.T) {
	var out bytes.Buffer
	// No database: route:list must not need one.
	rl := &commands.RouteList{Routes: bootstrap.Routes(tests.Config()), Out: &out}
	if err := rl.Run(t.Context(), nil); err != nil {
		t.Fatal(err)
	}
	s := out.String()
	for _, want := range []string{"GET /up", "GET /", "POST /welcome/ping", "GET /api/version"} {
		if !strings.Contains(s, want+"\n") {
			t.Errorf("route:list missing %q:\n%s", want, s)
		}
	}
	// Sorted by path, then method.
	lines := strings.Split(strings.TrimSpace(s), "\n")
	key := func(l string) string { m, p, _ := strings.Cut(l, " "); return p + " " + m }
	for i := 1; i < len(lines); i++ {
		if key(lines[i-1]) > key(lines[i]) {
			t.Errorf("not sorted: %q before %q", lines[i-1], lines[i])
		}
	}
}

func TestCommandsListed(t *testing.T) {
	names := map[string]bool{}
	for _, c := range bootstrap.Commands(tests.Config()) {
		names[c.Name()] = true
	}
	for _, want := range []string{"serve", "route:list", "migrate", "migrate:fresh", "make:migration", "db:seed", "inspire"} {
		if !names[want] {
			t.Errorf("missing command %q", want)
		}
	}
}
