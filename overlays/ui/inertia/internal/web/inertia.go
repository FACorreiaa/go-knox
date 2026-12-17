// inertia.go is the Inertia UI's file: it mounts gonertia on Echo and renders
// pages. It replaces the Templ UI's render.go.

package web

import (
	"bytes"
	"net/http"
	"net/url"
	"strings"

	"github.com/labstack/echo/v5"
	"github.com/romsar/gonertia/v3"

	"app/models"
	"app/services"
)

// Inertia mounts gonertia's middleware. Page routes get it through
// pageMiddleware (routes/pages.go); never mount gonertia with
// echo.WrapMiddleware(i.Middleware) instead. gonertia hands the handler a
// buffered writer and copies it out afterwards, so this wrapper:
//
//   - renders a handler's error inside that writer, through the error handler,
//     and still returns the error. Otherwise gonertia sees an empty 200 and
//     redirects an Inertia visit back to the Referer;
//   - restores c.Response() when it returns, even on a panic, so Recover's
//     error page is written to the client, not to the discarded buffer;
//   - keeps Cookie in Vary, which gonertia replaces with X-Inertia;
//   - stores the flash messages gonertia popped on the way in again when the
//     handler redirects without gonertia (as the auth middleware's c.Redirect
//     does), so the message reaches the page the redirect leads to. Validation
//     errors are dropped instead (see reflash).
func Inertia(i *gonertia.Inertia) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c *echo.Context) (err error) {
			outer := c.Response()
			if res, uerr := echo.UnwrapResponse(outer); uerr == nil {
				// Just before the status is written: covers gonertia's copy,
				// its 409 (which deletes Vary) and error pages alike.
				h := res.Header()
				res.Before(func() { addVary(h, "X-Inertia", "Cookie") })
			}
			defer c.SetResponse(outer)
			i.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				c.SetRequest(r)
				inner := echo.NewResponse(w, c.Logger())
				// Before the redirect reaches the real response: on a full
				// page load that write commits the session.
				inner.Before(func() {
					if isRedirect(inner.Status) {
						reflash(i, c.Request())
					}
				})
				c.SetResponse(inner)
				if err = next(c); err != nil {
					c.Echo().HTTPErrorHandler(c, err)
				}
			})).ServeHTTP(outer, c.Request())
			return err
		}
	}
}

func isRedirect(status int) bool {
	return status >= 300 && status < 400 && status != http.StatusNotModified
}

// reflash stores the request's flash messages and clear-history flag for the
// next request again. gonertia does so itself only in i.Redirect, i.Back and
// i.Location, and i.Redirect is its only exported way in, so the redirect
// that call writes is discarded. Storing data a gonertia redirect already
// stored again changes nothing.
//
// Validation errors are left out: they belong to the form the redirect came
// back to, and carried on they would show on whatever page the redirect chain
// ends at. Errors a handler sets with Back are stored by Back's own redirect,
// before this runs.
func reflash(i *gonertia.Inertia, r *http.Request) {
	r = r.WithContext(gonertia.SetValidationErrors(r.Context(), nil))
	i.Redirect(&bufferedWriter{header: http.Header{}}, r, "/")
}

// addVary adds each of names to h's Vary header unless it is already there.
func addVary(h http.Header, names ...string) {
	have := map[string]bool{}
	for _, v := range h.Values(echo.HeaderVary) {
		for f := range strings.SplitSeq(v, ",") {
			have[http.CanonicalHeaderKey(strings.TrimSpace(f))] = true
		}
	}
	for _, n := range names {
		if k := http.CanonicalHeaderKey(n); !have[k] {
			h.Add(echo.HeaderVary, n)
			have[k] = true
		}
	}
}

// ShareProps sets the props every page gets (see sharedProps) on the request,
// per request: gonertia's ShareProp is process-wide, so it must never hold
// anything about the user.
func ShareProps(s *services.Services) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c *echo.Context) error {
			ctx := c.Request().Context()
			for k, v := range sharedProps(c, s) {
				ctx = gonertia.SetProp(ctx, k, v)
			}
			c.SetRequest(c.Request().WithContext(ctx))
			return next(c)
		}
	}
}

// authUser is the logged-in user as pages see it (props.auth.user).
type authUser struct {
	ID            int64  `json:"id"`
	Name          string `json:"name"`
	Email         string `json:"email"`
	EmailVerified bool   `json:"email_verified"`
}

// sharedProps returns the props every page gets: auth ({"user": null} for a
// guest) and appName.
func sharedProps(c *echo.Context, s *services.Services) gonertia.Props {
	var user *authUser
	if u, ok := models.CurrentUser(c.Request().Context()); ok {
		user = &authUser{ID: u.ID, Name: u.Name, Email: u.Email, EmailVerified: u.EmailVerifiedAt != nil}
	}
	return gonertia.Props{
		"auth":    map[string]any{"user": user},
		"appName": s.Config.AppName,
	}
}

// Page renders component with props as a 200: JSON for an Inertia visit, the
// root template for a full page load.
func Page(c *echo.Context, s *services.Services, component string, props gonertia.Props) error {
	return PageStatus(c, s, http.StatusOK, component, props)
}

// PageStatus renders component with props and status. gonertia always writes
// a 200 for an Inertia visit, so the page is rendered into a buffer first and
// written with status afterwards; a failed render writes nothing.
func PageStatus(c *echo.Context, s *services.Services, status int, component string, props gonertia.Props) error {
	w := &bufferedWriter{header: http.Header{}}
	if err := s.UI.Inertia.Render(w, c.Request(), component, props); err != nil {
		return err
	}
	h := c.Response().Header()
	for k, v := range w.header {
		h[k] = v
	}
	if h.Get(echo.HeaderContentType) == echo.MIMETextHTML {
		h.Set(echo.HeaderContentType, echo.MIMETextHTMLCharsetUTF8)
	}
	// The response depends on X-Inertia even off the page routes (error
	// pages for unmatched routes or CSRF failures).
	addVary(h, "X-Inertia")
	c.Response().WriteHeader(status)
	_, err := c.Response().Write(w.buf.Bytes())
	return err
}

// Back redirects back to the page the request came from, with errs (field
// name to message) as props.errors on that page when there are any. The
// redirect is a 303, which a browser and Inertia both follow with a GET.
// "Back" is the Referer when it is on this host, "/" otherwise; a form
// handler uses BackOr to name its own page instead.
func Back(c *echo.Context, s *services.Services, errs map[string]string) error {
	return BackOr(c, s, errs, "/")
}

// BackOr is Back with fallback, a path on this site, in place of "/" when
// the request has no usable Referer (a no-referrer policy, a privacy
// extension, a proxy that rewrites Host). A form handler passes its form's
// URL, so the errors are shown on the form, not on a page that ignores them.
func BackOr(c *echo.Context, s *services.Services, errs map[string]string, fallback string) error {
	r := c.Request()
	if len(errs) > 0 {
		ve := make(gonertia.ValidationErrors, len(errs))
		for k, v := range errs {
			ve[k] = v
		}
		r = r.WithContext(gonertia.AddValidationErrors(r.Context(), ve))
		c.SetRequest(r)
	}
	s.UI.Inertia.Redirect(c.Response(), r, backURL(r, fallback), http.StatusSeeOther)
	return nil
}

// backURL returns the Referer's path and query when it points at this host,
// and fallback otherwise, so Back never redirects off the site. A path such
// as "//evil.example/" or "/\evil.example" counts as no Referer: a browser
// reads it as a URL on another host. A fallback that is not a local path is
// "/".
func backURL(r *http.Request, fallback string) string {
	if !isLocalPath(fallback) {
		fallback = "/"
	}
	u, err := url.Parse(r.Referer())
	if err != nil || u.Host != r.Host || (u.Scheme != "http" && u.Scheme != "https") {
		return fallback
	}
	if back := u.RequestURI(); isLocalPath(back) {
		return back
	}
	return fallback
}

// isLocalPath reports whether p is a path on this site, not one a browser
// reads as another host ("//host", "/\host").
func isLocalPath(p string) bool {
	return strings.HasPrefix(p, "/") && !strings.HasPrefix(p, "//") && !strings.HasPrefix(p, `/\`)
}

// Bind decodes the request body into dst through c.Bind: JSON, which Inertia
// 3's forms and router send, or a form. On a POST, c.Bind also binds path
// parameters but not the URL query, so a handler reads the same email as the
// throttle key (KeyIPEmail). dst's fields need json and form tags.
//
// c.Bind reads a urlencoded form from r.Form, which also holds the URL
// query, so a field missing from the body would be taken from the query.
// Bind hands it a request whose Form is the body's fields only.
func Bind(c *echo.Context, dst any) error {
	r := c.Request()
	mediaType, _, _ := strings.Cut(r.Header.Get(echo.HeaderContentType), ";")
	if strings.TrimSpace(mediaType) == echo.MIMEApplicationForm {
		if err := r.ParseForm(); err != nil {
			return echo.ErrBadRequest.Wrap(err)
		}
		body := *r
		body.Form = r.PostForm
		c.SetRequest(&body)
		defer c.SetRequest(r)
	}
	return c.Bind(dst)
}

// bufferedWriter is an http.ResponseWriter that keeps what is written.
type bufferedWriter struct {
	header http.Header
	buf    bytes.Buffer
}

func (w *bufferedWriter) Header() http.Header         { return w.header }
func (w *bufferedWriter) Write(p []byte) (int, error) { return w.buf.Write(p) }
func (w *bufferedWriter) WriteHeader(int)             {}
