package tests

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dbos-inc/dbos-transact-golang/dbos"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/labstack/echo/v5"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"

	"app/bootstrap"
	"app/config"
	"app/services"
	"app/workflows"
)

// AppName is the app name every test server runs with.
const AppName = "Knox Test App"

// baseURL keys the cookie jar; requests never leave the process.
const baseURL = "http://example.test"

// Config is the configuration test servers use: local env (cookies are not
// Secure, so the jar keeps them on http) and a fixed app name.
func Config() config.Config {
	return config.Config{
		AppName:                 AppName,
		AppEnv:                  "local",
		AppURL:                  baseURL,
		DatabaseURL:             DatabaseURL(),
		Addr:                    ":0",
		SessionLifetime:         2 * time.Hour,
		SessionRememberLifetime: 720 * time.Hour,
		BroadcastRetention:      time.Hour,
		BroadcastHeartbeat:      20 * time.Second,
		WorkflowVersion:         "1",
		OnboardingReminderAfter: 72 * time.Hour,
		Key:                     []byte("goknox-test-key-0123456789abcdef"), // 32 bytes
	}
}

var (
	wfOnce   sync.Once
	wfClient dbos.Client
	wfErr    error
)

// workflowsClient returns the process-wide workflows client, connecting it on
// first use. Like the pool it lives for the whole test binary.
func workflowsClient(t *testing.T) dbos.Client {
	t.Helper()
	migrated(t) // the client needs the dbos schema
	wfOnce.Do(func() {
		wfClient, wfErr = workflows.NewClient(context.Background(), Config(), slog.New(slog.DiscardHandler))
	})
	if wfErr != nil {
		t.Fatalf("workflows client: %v", wfErr)
	}
	return wfClient
}

// Option adjusts the services before the server is built.
type Option func(*services.Services)

// WithServices runs fn on the services before bootstrap.NewServer.
func WithServices(fn func(*services.Services)) Option { return Option(fn) }

// Client drives the app's Echo instance in process (e.ServeHTTP), keeping
// cookies between requests like a browser.
type Client struct {
	t       *testing.T
	e       *echo.Echo
	jar     http.CookieJar
	headers http.Header
	pool    *pgxpool.Pool
	mail    *FakeMailer
	log     *slog.Logger
	svc     *services.Services
	loginAs *sync.Once    // shared by clones, which share e
	srv     *sharedServer // shared by clones; see Server
	clock   *clock        // the throttles' clock; shared by clones
}

// clock is a stopped clock: the throttles see no time pass unless a test
// calls Advance, so a limit test never depends on how fast the machine is.
type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (k *clock) Now() time.Time {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.t
}

// Advance moves the throttles' clock forward by d.
func (c *Client) Advance(d time.Duration) {
	c.clock.mu.Lock()
	defer c.clock.mu.Unlock()
	c.clock.t = c.clock.t.Add(d)
}

// New builds the app against the test database. Requests carry
// Sec-Fetch-Site: same-origin unless WithoutFetchMetadata is used. The
// throttles run on a stopped clock; see Advance.
func New(t *testing.T, opts ...Option) *Client {
	t.Helper()
	pool := DB(t)
	queue, err := river.NewClient(riverpgxv5.New(pool), &river.Config{})
	if err != nil {
		t.Fatalf("river client: %v", err)
	}
	log := slog.New(slog.NewTextHandler(t.Output(), &slog.HandlerOptions{Level: slog.LevelWarn}))
	s := services.New(Config(), pool, queue, log, services.WithSessionCleanup(0))
	t.Cleanup(s.Close) // before anything below can t.Fatalf
	s.Workflows = workflowsClient(t)
	// Registered after DB(t), so the hub stops before the tables are truncated.
	hubCtx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	if err := s.StartHub(hubCtx); err != nil {
		t.Fatalf("broadcast hub: %v", err)
	}
	clk := &clock{t: time.Now()}
	s.Now = clk.Now
	for _, o := range opts {
		o(s)
	}
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	return &Client{
		t:       t,
		e:       bootstrap.NewServer(s),
		jar:     jar,
		headers: http.Header{"Sec-Fetch-Site": {"same-origin"}},
		pool:    pool,
		mail:    &FakeMailer{},
		log:     log,
		svc:     s,
		loginAs: &sync.Once{},
		srv:     &sharedServer{},
		clock:   clk,
	}
}

// StopHub stops the client's broadcast hub and waits for it, ending every
// open subscription (and so every stream). Safe to call more than once.
func (c *Client) StopHub() { c.svc.StopHub() }

// Echo returns the server, e.g. to add a route a test needs.
func (c *Client) Echo() *echo.Echo { return c.e }

func (c *Client) clone() *Client {
	cp := *c
	cp.headers = c.headers.Clone()
	return &cp
}

// WithoutFetchMetadata returns a client that sends no Sec-Fetch-Site header,
// like an old browser or a non-browser client. It shares the cookie jar.
func (c *Client) WithoutFetchMetadata() *Client {
	cp := c.clone()
	cp.headers.Del("Sec-Fetch-Site")
	return cp
}

// WithHeader returns a client that also sends the header. It shares the cookie jar.
func (c *Client) WithHeader(key, value string) *Client {
	cp := c.clone()
	cp.headers.Set(key, value)
	return cp
}

// Cookie returns the value of the named cookie in the jar, or "".
func (c *Client) Cookie(name string) string {
	u, _ := url.Parse(baseURL + "/")
	for _, ck := range c.jar.Cookies(u) {
		if ck.Name == name {
			return ck.Value
		}
	}
	return ""
}

func (c *Client) Get(path string) *Response { return c.do(http.MethodGet, path, nil, nil) }

func (c *Client) GetJSON(path string) *Response {
	return c.do(http.MethodGet, path, nil, http.Header{"Accept": {"application/json"}})
}

// PostJSON posts v encoded as a JSON body.
func (c *Client) PostJSON(path string, v any) *Response {
	c.t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		c.t.Fatalf("PostJSON: %v", err)
	}
	return c.do(http.MethodPost, path, bytes.NewReader(b),
		http.Header{"Content-Type": {"application/json"}, "Accept": {"application/json"}})
}

// Delete sends DELETE with a JSON Accept header.
func (c *Client) Delete(path string) *Response {
	return c.do(http.MethodDelete, path, nil, http.Header{"Accept": {"application/json"}})
}

func (c *Client) PostForm(path string, v url.Values) *Response {
	return c.do(http.MethodPost, path, strings.NewReader(v.Encode()),
		http.Header{"Content-Type": {"application/x-www-form-urlencoded"}})
}

// do sends path as written (no cleaning), so "/build/../up" reaches Echo as is.
func (c *Client) do(method, path string, body io.Reader, extra http.Header) *Response {
	c.t.Helper()
	req := httptest.NewRequest(method, baseURL+path, body)
	for k, vs := range c.headers {
		req.Header[k] = append([]string(nil), vs...)
	}
	for k, vs := range extra {
		req.Header[k] = append([]string(nil), vs...)
	}
	for _, ck := range c.jar.Cookies(req.URL) {
		req.AddCookie(ck)
	}

	rec := httptest.NewRecorder()
	c.e.ServeHTTP(rec, req)
	res := rec.Result()
	c.jar.SetCookies(req.URL, res.Cookies())

	return &Response{t: c.t, req: method + " " + path, Code: rec.Code, Header: rec.Header(), Body: rec.Body.String()}
}

// Response is a recorded response with chainable assertions.
type Response struct {
	t      *testing.T
	req    string
	Code   int
	Header http.Header
	Body   string
}

// Cookies returns the cookies named name that the response sets.
func (r *Response) Cookies(name string) []*http.Cookie {
	var out []*http.Cookie
	for _, ck := range (&http.Response{Header: r.Header}).Cookies() {
		if ck.Name == name {
			out = append(out, ck)
		}
	}
	return out
}

func (r *Response) AssertOK() *Response {
	r.t.Helper()
	return r.AssertStatus(http.StatusOK)
}

func (r *Response) AssertStatus(code int) *Response {
	r.t.Helper()
	if r.Code != code {
		r.t.Fatalf("%s: status %d, want %d\n%s", r.req, r.Code, code, r.Body)
	}
	return r
}

func (r *Response) AssertSee(s string) *Response {
	r.t.Helper()
	if !strings.Contains(r.Body, s) {
		r.t.Fatalf("%s: body does not contain %q\n%s", r.req, s, r.Body)
	}
	return r
}

func (r *Response) AssertDontSee(s string) *Response {
	r.t.Helper()
	if strings.Contains(r.Body, s) {
		r.t.Fatalf("%s: body contains %q\n%s", r.req, s, r.Body)
	}
	return r
}

// AssertJSON checks that the body is a JSON object containing every key in
// want with an equal value (other keys are ignored).
func (r *Response) AssertJSON(want map[string]any) *Response {
	r.t.Helper()
	var got map[string]any
	if err := json.Unmarshal([]byte(r.Body), &got); err != nil {
		r.t.Fatalf("%s: body is not a JSON object: %v\n%s", r.req, err, r.Body)
	}
	b, err := json.Marshal(want)
	if err != nil {
		r.t.Fatal(err)
	}
	var norm map[string]any // 404 (int) becomes float64, as in got
	_ = json.Unmarshal(b, &norm)
	for k, v := range norm {
		if gv, ok := got[k]; !ok || !reflect.DeepEqual(gv, v) {
			r.t.Fatalf("%s: JSON %q = %v, want %v\n%s", r.req, k, gv, v, r.Body)
		}
	}
	return r
}
