package commands

import (
	"context"
	"fmt"
	"io"
	"os"
	"sort"

	"github.com/labstack/echo/v5"
)

// RouteList prints every registered route as "METHOD PATH", sorted by path
// then method. Routes builds the server without a database.
type RouteList struct {
	Routes func() echo.Routes
	Out    io.Writer // defaults to os.Stdout
}

func (*RouteList) Name() string        { return "route:list" }
func (*RouteList) Description() string { return "List the HTTP routes" }

func (c *RouteList) Run(_ context.Context, _ []string) error {
	out := c.Out
	if out == nil {
		out = os.Stdout
	}
	routes := append(echo.Routes(nil), c.Routes()...)
	sort.Slice(routes, func(i, j int) bool {
		if routes[i].Path != routes[j].Path {
			return routes[i].Path < routes[j].Path
		}
		return routes[i].Method < routes[j].Method
	})
	for _, r := range routes {
		if _, err := fmt.Fprintf(out, "%s %s\n", r.Method, r.Path); err != nil {
			return err
		}
	}
	return nil
}
